# Pullabel Annotate v1 Implementation Plan

> **Superseded.** This is the plan the first version was built from, kept as a record. The product changed during the build, and `README.md` describes how it works now. In particular: there's no `raters_per_mr` (every rater labels every MR once), no `exclude_authors` (authors label their own MRs), dataset owners label only if they're listed as raters, raters come from a list of GitLab groups and people, and sign-in also accepts a read-only personal access token.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A self-hosted web app where a team defines label keys, queues merged GitLab MRs, labels them blindly with N raters each, and exports raw labels as JSONL, without the server ever requesting or storing MR content.

**Architecture:** One Go binary serves a JSON API and an embedded React SPA. The SPA signs in to GitLab with OAuth PKCE and fetches all MR data straight from GitLab using the user's token. At login the SPA hands that token to the server once; the server calls only `/user` and `/groups` to establish identity, creates its own session, and discards the token. The server stores only dataset settings, label keys, MR references (project ID, IID, merge SHA) and labels, in Postgres or SQLite.

**Tech Stack:** Go 1.27 (stdlib `net/http`, `database/sql`, `github.com/jackc/pgx/v5/stdlib`, `modernc.org/sqlite`), React 18 + TypeScript + Vite + `react-router-dom` + Vitest, Docker (distroless), GitHub Actions.

**Spec:** `README.md` in this repo (the project page). This plan adds the API and data details the README leaves open.

## Global Constraints

- Module path: `github.com/DigasNikas/pullabel-annotate`. License: Apache 2.0.
- v1 supports GitLab only (GitLab.com and self-managed). OAuth scope: `read_api`. The GitLab OAuth application must be created as **non-confidential** so PKCE works without a client secret.
- The server makes exactly two kinds of forge calls: `GET /api/v4/user` and `GET /api/v4/groups`. Any other forge call from Go code is a bug.
- Never stored: code, diffs, MR titles/descriptions/comments, file paths, branch names, project paths, author IDs, forge tokens. Stored: project ID, MR IID, merge SHA, sampling method, rater forge user ID, label key, timestamps.
- Tool 1 does not interpret labels: no consensus, no key ordering, no write-back to the forge.
- Raters never receive other raters' labels from any endpoint. Only owners and admins can export.
- Config env vars: `FORGE_URL` (required), `FORGE_CLIENT_ID` (required), `ALLOWED_GROUPS` (required; comma-separated full group paths, or `*` for any forge user), `ADMINS` (comma-separated usernames, optional), `DATABASE_URL` (required; `postgres://…` or `sqlite:///path` or `sqlite::memory:`), `PUBLIC_URL` (required; e.g. `https://pullabel.example.com`), `LISTEN_ADDR` (default `:8080`).
- All API errors are JSON `{"error":"<code>"}` with codes: `unauthenticated` (401), `forbidden` (403), `not_allowed` (403, login outside allowed groups), `not_found` (404), `invalid` (400), `conflict` (409).
- Session cookie: `pullabel_session`, HttpOnly, SameSite=Lax, Secure when `PUBLIC_URL` is https, TTL 12h, stored server-side.
- Mutating requests (POST/PUT/PATCH/DELETE) must carry `Content-Type: application/json` and an `Origin` equal to `PUBLIC_URL`'s origin, else 403 `forbidden`.
- Label key: 1–64 characters after trimming, no control characters, unique within a dataset, immutable (never renamed).
- Frontend keeps the GitLab token in `sessionStorage` only. No third-party scripts, no inline scripts.
- Commits: plain messages, no AI attribution trailers.
- Development happens in containers. No Go or Node toolchain on the host. `dev/compose.yml` defines `go` (golang:1.27), `node` (node:24), and `postgres` (postgres:17) services with the repo bind-mounted at `/src` and named volumes for Go module/build caches and `web/node_modules`. A `Makefile` wraps them: `make go-test` (`go vet` + `go test -race ./...` with `PULLABEL_TEST_POSTGRES_URL` pointing at the dev Postgres), `make web-test`, `make web-build`, `make build` (web then Go binary), `make image`, `make dev` (app on :8080 against dev Postgres), `make shell-go`, `make shell-node`. Wherever a step below says `go …` or `npx …`/`npm …`, run it through these targets or `docker compose -f dev/compose.yml run --rm go|node …`.
- Must run on Kubernetes with several replicas: stateless processes (sessions in the DB), migrations safe under concurrent startup, `/healthz` (liveness, process only) and `/readyz` (readiness, pings DB), graceful shutdown on SIGTERM. SQLite is single-replica only.
- Release images are multi-arch (`linux/amd64`, `linux/arm64`), built and pushed only by CI to `ghcr.io/digasnikas/pullabel-annotate`, signed with cosign keyless, with an SBOM attached.

## Review Focus

- MRs merged by fast-forward have `merge_commit_sha: null`; squashed MRs have `squash_commit_sha`. The client must fall back `merge_commit_sha ?? squash_commit_sha ?? sha` (Task 8 test `pickMergeSha`).
- A user in a subgroup (`acme/eng/sre`) of an allowed or member group (`acme/eng`) must match, and so must a user in an ancestor group (GitLab inheritance). A user in a sibling group with a shared prefix (`acme/engineering-old` vs `acme/eng`) must not (Task 3 test `TestGroupMatches`).
- Two raters labeling the last open slot at the same time must not exceed `raters_per_mr` (Task 5 test `TestLabelRespectsTargetUnderRace`).
- The rater's GitLab token expires (2h) while they work. A 401 from GitLab must send them back through sign-in and return them to the page they were on, not show a blank queue (Task 8 test `handles gitlab 401 by restarting login`).
- A user removed from a member group keeps an existing session until it expires; at next login they lose access. Re-login must recompute groups, not reuse old ones (Task 3 test `TestLoginRefreshesGroups`).

---

## File Structure

```
LICENSE                              Apache 2.0
go.mod / go.sum
cmd/pullabel/main.go                 wiring: config, DB, migrate, HTTP server
internal/config/config.go            env parsing and validation
internal/store/store.go              Store type, Open(dsn), dialect rebind, Migrate
internal/store/schema.sql            portable schema (TEXT/BIGINT/INTEGER only)
internal/store/datasets.go           datasets, keys, members, sources
internal/store/items.go              items, labels, skips, queue, export rows
internal/store/sessions.go           sessions
internal/forge/gitlab.go             Identity(token) -> user + group paths
internal/auth/groups.go              GroupMatches
internal/auth/session.go             login/logout/me handlers, session middleware
internal/httpapi/server.go           router, JSON helpers, CSRF/Origin guard, CSP
internal/httpapi/datasets.go         dataset + key handlers, role resolution
internal/httpapi/labeling.go         items, queue, label, skip handlers
internal/httpapi/export.go           JSONL export
web/embed.go                         //go:embed all:dist
web/ (Vite app)
  src/config.ts                      fetch /api/config
  src/oauth.ts                       PKCE login, callback, token storage
  src/api.ts                         Pullabel API client
  src/gitlab.ts                      GitLab API client (browser-side)
  src/sampling.ts                    sampleAll, sampleRandom
  src/pages/{Datasets,DatasetEdit,AddMRs,Label,Callback}.tsx
Dockerfile, docker-compose.yml, .github/workflows/ci.yml
```

## API Contract (shared by Tasks 3–10)

| Method & path | Who | Body / response |
| --- | --- | --- |
| `GET /api/config` | anyone | `{"forge":"gitlab","forge_url":"…","client_id":"…"}` |
| `POST /api/session` | anyone | in `{"access_token"}` → `{"user":{"id":1234,"username":"alice","admin":false}}` + cookie |
| `DELETE /api/session` | signed in | 204 |
| `GET /api/me` | signed in | `{"user":{…}}` |
| `GET /api/datasets` | signed in | `[{"id","name","role"}]`, role ∈ `admin`,`owner`,`rater` |
| `POST /api/datasets` | signed in | in `DatasetInput` → 201 `Dataset` |
| `GET /api/datasets/{id}` | rater+ | `Dataset` |
| `PATCH /api/datasets/{id}` | owner/admin | in partial `DatasetInput` (no `keys`) → `Dataset` |
| `POST /api/datasets/{id}/keys` | owner/admin | in `{"key"}` → 201 |
| `PATCH /api/datasets/{id}/keys/{key}` | owner/admin | in `{"retired":bool}` → 204 |
| `DELETE /api/datasets/{id}/keys/{key}` | owner/admin | 204, or 409 if any label uses it |
| `POST /api/datasets/{id}/items` | owner/admin | in `{"items":[ItemRef]}` (≤1000) → `{"added":n,"skipped":m}` |
| `GET /api/datasets/{id}/queue?limit=20` | rater+ | `{"items":[ItemRef]}` |
| `PUT /api/datasets/{id}/items/{project_id}/{mr_iid}/label` | rater+ | in `{"key"}` → 204 |
| `POST /api/datasets/{id}/items/{project_id}/{mr_iid}/skip` | rater+ | 204 |
| `GET /api/datasets/{id}/export` | owner/admin | `application/x-ndjson` |

```
DatasetInput { name: string(1..200), raters_per_mr: int(1..50), exclude_authors: bool,
               source_project_ids: int64[] (1..100), keys: string[] (1..100),
               members: [{kind:"group"|"user", ref:string}] }   // user ref = forge user id as string
Dataset      { id, name, raters_per_mr, exclude_authors, source_project_ids, owner_id,
               keys:[{key, retired}], members:[…], role,
               progress:{items, complete, mine} }   // complete = items with >= raters_per_mr labels
ItemRef      { project_id:int64, mr_iid:int64, merge_sha:string(hex 7..64), sampled_by:"all"|"random"|"manual" }
               // queue responses omit sampled_by
```

"rater+" means: admin, owner, a member user, or a user whose groups `GroupMatches` a member group. Admins who are not owner or member can manage but get 403 on queue/label/skip.

Export row (one per label, field order fixed):

```json
{"format":1,"dataset":"<name>","forge":"gitlab","project_id":42,"mr_iid":1187,"merge_sha":"3f9c2e1a","rater":"gitlab:1234","label":"low","labeled_at":"2026-11-30T14:02:11Z","sampled_by":"random"}
```

---

### Task 1: Licenses, Go module, config, health endpoint

**Files:**
- Create: `LICENSE` (Apache 2.0, copyright "2026 Diogo Nicolau"), also `~/pullabel-classify/LICENSE` (same text, own commit/push in that repo)
- Create: `go.mod`, `internal/config/config.go`, `cmd/pullabel/main.go`
- Test: `internal/config/config_test.go`

**Interfaces:**
- Produces: `type Config struct { ForgeURL, ForgeClientID, PublicURL, DatabaseURL, ListenAddr string; AllowedGroups []string; AllowAll bool; Admins []string }`; `func Load(getenv func(string) string) (Config, error)`; `func (c Config) SecureCookies() bool`

- [ ] **Step 1:** Create `dev/compose.yml` and `Makefile` per Global Constraints (plus `.gitignore`). `make shell-go` then `go version` shows 1.27.x. Inside it: `go mod init github.com/DigasNikas/pullabel-annotate`. Check that files created in the container are owned by your host user; if not, run the services with `user: "${UID}:${GID}"` and `HOME=/tmp` and pass those from the Makefile.
- [ ] **Step 2: Write failing tests** in `config_test.go`:
  - `TestLoadValid`: all vars set, `ALLOWED_GROUPS=" acme/eng , acme/ops "`, `ADMINS="alice,bob"` → `AllowedGroups == ["acme/eng","acme/ops"]`, `Admins == ["alice","bob"]`, `ListenAddr == ":8080"`, `FORGE_URL` trailing slash trimmed.
  - `TestLoadAllowAll`: `ALLOWED_GROUPS="*"` → `AllowAll == true`, `AllowedGroups` empty.
  - `TestLoadMissingRequired`: table over each required var unset → error naming that var.
  - `TestLoadRejectsBadURLs`: `FORGE_URL=gitlab.com` (no scheme) → error; `PUBLIC_URL=https://x/path` with path → error.
  - `TestSecureCookies`: https PUBLIC_URL → true, http → false.
- [ ] **Step 3:** Run `go test ./internal/config/` → FAIL (undefined).
- [ ] **Step 4:** Implement `Load`. Use `net/url` to validate scheme http/https and empty path for `PUBLIC_URL`.
- [ ] **Step 5:** `main.go`: load config (exit 1 with message on error), serve `GET /healthz` → 200 `ok` on `ListenAddr`. Store/router wiring is added in later tasks.
- [ ] **Step 6:** `go test ./... && go vet ./...` → PASS.
- [ ] **Step 7:** Commit `Add license, Go module and config loading`. In `~/pullabel-classify`: add LICENSE, commit `Add Apache 2.0 license`, push.

### Task 2: Store (schema, migrations, both dialects)

**Files:**
- Create: `internal/store/{store.go,schema.sql,datasets.go,items.go,sessions.go}`
- Test: `internal/store/{store_test.go,datasets_test.go,items_test.go,sessions_test.go}`

**Interfaces:**
- Produces:
  - `func Open(ctx context.Context, dsn string) (*Store, error)` (runs `Migrate`); `func (s *Store) Close() error`
  - Types: `Dataset{ID, Name string; OwnerID int64; RatersPerMR int; ExcludeAuthors bool; SourceProjectIDs []int64; Keys []Key; Members []Member; CreatedAt time.Time}`, `Key{Key string; Retired bool}`, `Member{Kind, Ref string}`, `Item{DatasetID string; ProjectID, MRIID int64; MergeSHA, SampledBy string}`, `Session{ID string; UserID int64; Username string; Groups []string; Admin bool; ExpiresAt time.Time}`, `ExportRow{ProjectID, MRIID int64; MergeSHA, SampledBy string; RaterID int64; Key string; LabeledAt time.Time}`, `Progress{Items, Complete, Mine int}`
  - Errors: `ErrNotFound`, `ErrConflict`
  - Datasets: `CreateDataset(ctx, d Dataset) (Dataset, error)`, `GetDataset(ctx, id) (Dataset, error)`, `ListDatasets(ctx) ([]Dataset, error)`, `UpdateDataset(ctx, d Dataset) error` (name, raters, exclude_authors, sources, members), `AddKey(ctx, id, key) error` (ErrConflict on duplicate), `SetKeyRetired(ctx, id, key, retired bool) error`, `DeleteKey(ctx, id, key) error` (ErrConflict if used)
  - Items: `AddItems(ctx, datasetID string, items []Item) (added, skipped int, err error)`, `Queue(ctx, datasetID string, raterID int64, limit int) ([]Item, error)`, `SetLabel(ctx, datasetID string, projectID, mrIID, raterID int64, key string, now time.Time) error`, `Skip(ctx, datasetID string, projectID, mrIID, raterID int64) error`, `Progress(ctx, datasetID string, raterID int64) (Progress, error)`, `ExportRows(ctx, datasetID string, fn func(ExportRow) error) error`
  - Sessions: `CreateSession(ctx, s Session) error`, `GetSession(ctx, id string, now time.Time) (Session, error)` (ErrNotFound if expired), `DeleteSession(ctx, id) error`

Schema decisions: IDs are 16 random bytes hex. Times are RFC 3339 UTC TEXT. Booleans INTEGER 0/1. Lists (`source_project_ids`, session `groups`) are JSON TEXT. Tables: `datasets`, `label_keys(dataset_id,key,retired,position, PK(dataset_id,key))`, `dataset_members(dataset_id,kind,ref, PK all)`, `items(dataset_id,project_id,mr_iid,merge_sha,sampled_by,added_at, PK(dataset_id,project_id,mr_iid))`, `labels(dataset_id,project_id,mr_iid,rater_id,key,labeled_at, PK(dataset_id,project_id,mr_iid,rater_id))`, `skips(dataset_id,project_id,mr_iid,rater_id, PK all)`, `sessions(id,user_id,username,groups,admin,expires_at)`, `schema_version(version)`. SQL is written with `?` placeholders; `rebind` converts to `$n` for Postgres. DSN `postgres://…` → pgx, `sqlite:///path` or `sqlite::memory:` → modernc (enable `PRAGMA foreign_keys=ON`, `busy_timeout=5000`; for `:memory:` set `MaxOpenConns(1)`).

Queue order: items with fewest labels first, then `added_at`, then `project_id`, `mr_iid`. Excludes items the rater labeled or skipped and items already at `raters_per_mr` labels.

`SetLabel` rules, inside one transaction: item must exist (ErrNotFound); key must exist and not be retired (ErrConflict); if the rater already has a label → update it; otherwise insert only if the current label count < `raters_per_mr` (ErrConflict). On Postgres lock the item row with `SELECT … FOR UPDATE`; on SQLite open the transaction with `BEGIN IMMEDIATE` semantics (single writer).

- [ ] **Step 1: Write failing tests** (helper `newTestStore(t)` opens `sqlite::memory:`; if `PULLABEL_TEST_POSTGRES_URL` is set, each test also runs against Postgres via `t.Run("postgres", …)` on a fresh schema):
  - `TestRebind`: `"a=? AND b=?"` → `"a=$1 AND b=$2"`; `'?'` inside a quoted string untouched.
  - `TestMigrateIdempotent`: `Open` twice on the same file DSN → no error, `schema_version` = 1.
  - `TestMigrateConcurrent` (Postgres only): 5 goroutines `Open` the same fresh database at once → all succeed, `schema_version` has one row. `Migrate` holds `pg_advisory_lock(<fixed int64>)` for its duration on Postgres.
  - `TestPing`: `s.Ping(ctx)` nil on a live store, error after `Close`.
  - `TestCreateGetDataset`: round-trips all fields; keys keep insertion order.
  - `TestAddKeyDuplicate` → ErrConflict. `TestDeleteKeyUsed` → ErrConflict; unused → deleted.
  - `TestAddItemsSkipsDuplicates`: add 3, re-add 2 of them + 1 new → `added=1, skipped=2`.
  - `TestQueueExcludesLabeledSkippedAndComplete`: N=2, items A,B,C,D; rater 1 labels A, skips B; raters 2,3 label C → queue for rater 1 = [D]; queue for rater 4 = [B, D, A] (B and D have 0 labels, in added order; A has 1; C is complete).
  - `TestSetLabelUpdatesOwn`: label then relabel → one row, new key.
  - `TestSetLabelRejectsRetiredAndUnknown` → ErrConflict.
  - `TestSetLabelRespectsTarget`: N=1, rater 1 labels, rater 2 → ErrConflict.
  - `TestLabelRespectsTargetUnderRace`: N=1, 10 goroutines with distinct raters call `SetLabel` on one item → exactly 1 success, label count 1. (File-backed SQLite in `t.TempDir()`, not `:memory:`.)
  - `TestProgress`: items/complete/mine counts match a small fixture.
  - `TestExportRowsOrder`: rows ordered by project_id, mr_iid, rater_id; carry sampled_by.
  - `TestSessionExpiry`: expired session → ErrNotFound; groups round-trip.
- [ ] **Step 2:** `go test ./internal/store/` → FAIL.
- [ ] **Step 3:** Implement. `go get github.com/jackc/pgx/v5 modernc.org/sqlite`.
- [ ] **Step 4:** `go test -race ./internal/store/` → PASS.
- [ ] **Step 5:** Commit `Add store with SQLite and Postgres support`.

### Task 3: GitLab identity, group matching, sessions, HTTP guards

**Files:**
- Create: `internal/forge/gitlab.go`, `internal/auth/groups.go`, `internal/auth/session.go`, `internal/httpapi/server.go`
- Test: `internal/forge/gitlab_test.go`, `internal/auth/groups_test.go`, `internal/auth/session_test.go`, `internal/httpapi/server_test.go`

**Interfaces:**
- Consumes: `config.Config`, `store.Store` sessions.
- Produces:
  - `type Identity struct { ID int64; Username string; Groups []string }`; `type IdentityProvider interface { Identity(ctx context.Context, token string) (Identity, error) }`; `func NewGitLab(baseURL string, client *http.Client) IdentityProvider`; `var ErrInvalidToken`
  - `func GroupMatches(userGroups []string, target string) bool`
  - `type User struct { ID int64 \`json:"id"\`; Username string \`json:"username"\`; Admin bool \`json:"admin"\`; Groups []string \`json:"-"\` }`; `func UserFrom(ctx) (User, bool)`
  - `type Auth struct{…}`; `func NewAuth(cfg config.Config, st *store.Store, idp IdentityProvider, now func() time.Time) *Auth`; methods `Login`, `Logout`, `Me` (http.HandlerFunc), `Require(next http.Handler) http.Handler`
  - `func NewServer(cfg config.Config, st *store.Store, idp forge.IdentityProvider, ui fs.FS) http.Handler`; helpers `writeJSON(w, status, v)`, `writeError(w, status, code)`, `readJSON(r, v) error` (rejects unknown fields, 1 MiB limit)

GitLab calls: `GET {FORGE_URL}/api/v4/user` (401 → `ErrInvalidToken`) and `GET {FORGE_URL}/api/v4/groups?min_access_level=10&per_page=100&page=N` until a page returns fewer than 100 items; group path = `full_path`. 10s timeout.

`GroupMatches`: true if any user group `u` satisfies `u == t`, `strings.HasPrefix(u, t+"/")`, or `strings.HasPrefix(t, u+"/")`.

Login: identity from token → if not `AllowAll` and no allowed group matches → 403 `not_allowed`; admin = username in `Admins`; create session (random 32-byte hex ID); set cookie. The token is not stored or logged.

- [ ] **Step 1: Write failing tests:**
  - `TestGitLabIdentity` (httptest server): returns user 1234/alice and groups across 2 pages (100 + 3); asserts the `Authorization: Bearer` header and that only `/api/v4/user` and `/api/v4/groups` were requested.
  - `TestGitLabInvalidToken`: 401 → `ErrInvalidToken`.
  - `TestGroupMatches`: table — (`[acme/eng]`,`acme/eng`)=true; (`[acme/eng/sre]`,`acme/eng`)=true; (`[acme]`,`acme/eng`)=true; (`[acme/engineering-old]`,`acme/eng`)=false; (`[]`,`acme`)=false.
  - `TestLoginSuccess`: fake IdP → 200, body user JSON, `Set-Cookie` has HttpOnly, SameSite=Lax; session stored.
  - `TestLoginNotAllowed` → 403 `not_allowed`, no cookie. `TestLoginInvalidToken` → 401 `unauthenticated`.
  - `TestLoginAdmin`: username in ADMINS → `"admin":true`.
  - `TestLoginRefreshesGroups`: login with groups [a], then IdP returns [b], login again → new session holds [b].
  - `TestMeRequiresSession` → 401; after login → user. `TestLogoutDeletesSession` → 204, then `/api/me` 401.
  - `TestOriginGuard` (server_test): POST without `Origin` → 403; wrong origin → 403; `text/plain` content type → 403; correct → passes through.
  - `TestSecurityHeaders`: every response has `Content-Security-Policy` = `default-src 'self'; connect-src 'self' <FORGE_URL origin>; img-src 'self' data: <FORGE_URL origin>; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`, plus `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`.
  - `TestConfigEndpoint`: `/api/config` returns forge, forge_url, client_id.
  - `TestReadyz`: 200 `ok` with a live store; 503 after the store is closed. `/healthz` stays 200 either way.
- [ ] **Step 2:** `go test ./internal/...` → FAIL.
- [ ] **Step 3:** Implement. Router uses Go 1.22+ method patterns (`"POST /api/session"`).
- [ ] **Step 4:** `go test -race ./internal/...` → PASS.
- [ ] **Step 5:** Commit `Add GitLab sign-in, sessions and HTTP guards`.

### Task 4: Dataset and key API with role resolution

**Files:**
- Create: `internal/httpapi/datasets.go`
- Test: `internal/httpapi/datasets_test.go` (shared test helper `newTestServer(t) (*httptest.Server, *store.Store, loginAs func(id int64, username string, groups []string, admin bool) *http.Client)` in `internal/httpapi/helpers_test.go`)

**Interfaces:**
- Consumes: Task 2 store dataset methods, Task 3 `UserFrom`, `GroupMatches`, JSON helpers.
- Produces: `func roleFor(u auth.User, d store.Dataset) string` returning `"owner"`, `"rater"`, `"admin"` or `""` (precedence owner > rater > admin); `func canRate(u auth.User, d store.Dataset) bool` (owner or member). Task 5 uses both.

Validation per `DatasetInput` in the API contract; key rules per Global Constraints; duplicate keys in the input → 400 `invalid`. `GET /api/datasets` lists only datasets where `roleFor` is non-empty. `progress.mine` is the caller's label count.

- [ ] **Step 1: Write failing tests:**
  - `TestCreateDataset`: valid input → 201; owner_id = caller; role `owner`; keys in order, all `retired:false`.
  - `TestCreateDatasetValidation`: table — empty name, raters 0, raters 51, no keys, key `""`, key with `\n`, 65-char key, duplicate keys, member kind `team`, empty sources → 400 `invalid`.
  - `TestListDatasetsVisibility`: owner sees it; member user sees it as `rater`; user in subgroup of a member group sees it; unrelated user gets `[]`; admin sees it as `admin`.
  - `TestGetDatasetForbidden`: unrelated user → 404 `not_found` (don't reveal existence).
  - `TestPatchDatasetOwnerOnly`: rater → 403; owner → 200 with changes.
  - `TestKeyLifecycle`: add `critical` → 201; add again → 409; retire → 204 and GET shows `retired:true`; delete unused → 204; delete used (seed label) → 409.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** `go test -race ./internal/httpapi/` → PASS.
- [ ] **Step 5:** Commit `Add dataset and label key API`.

### Task 5: Items, queue, labels, skips

**Files:**
- Create: `internal/httpapi/labeling.go`
- Test: `internal/httpapi/labeling_test.go`

**Interfaces:**
- Consumes: Task 2 item methods, Task 4 `roleFor`, `canRate`.

Validation: `project_id` must be in `source_project_ids` (400); `merge_sha` matches `^[0-9a-f]{7,64}$`; `sampled_by` in enum; 1–1000 items; `limit` 1–100, default 20. Store `ErrConflict` → 409, `ErrNotFound` → 404.

- [ ] **Step 1: Write failing tests:**
  - `TestAddItemsOwnerOnly`: rater → 403; owner → `{"added":2,"skipped":0}`.
  - `TestAddItemsValidation`: project not in sources, bad sha `XYZ`, sampled_by `stratified`, 1001 items → 400.
  - `TestQueueBlind`: after rater A labels item 1, rater B's queue response JSON contains no `key`/`label` fields and item 1 is still present for B.
  - `TestLabelFlow`: PUT label → 204; queue for that rater excludes it; GET dataset `progress.mine` = 1.
  - `TestLabelRetiredKey` → 409; unknown item → 404; admin who isn't a member → 403.
  - `TestSkip`: skip → 204; item gone from that rater's queue only.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** PASS with `-race`.
- [ ] **Step 5:** Commit `Add labeling queue and label endpoints`.

### Task 6: JSONL export

**Files:**
- Create: `internal/httpapi/export.go`
- Test: `internal/httpapi/export_test.go`

**Interfaces:**
- Consumes: `store.ExportRows`, `roleFor`.

Response: `Content-Type: application/x-ndjson`, `Content-Disposition: attachment; filename="<dataset-id>.jsonl"`, rows streamed per the export row format in the API contract (field order fixed: write via a struct with ordered fields, `labeled_at` in RFC 3339 UTC seconds).

- [ ] **Step 1: Write failing tests:**
  - `TestExportOwnerOnly`: rater → 403; admin → 200.
  - `TestExportRows`: 2 items × 2 raters → 4 lines; first line equals exactly `{"format":1,"dataset":"risk","forge":"gitlab","project_id":42,"mr_iid":7,"merge_sha":"abcdef1","rater":"gitlab:1","label":"low","labeled_at":"2026-11-30T14:02:11Z","sampled_by":"random"}`.
  - `TestExportEmpty`: no labels → 200, empty body.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** PASS.
- [ ] **Step 5:** Commit `Add JSONL export`.

### Task 7: Web scaffold, UI embedding, PKCE sign-in

**Files:**
- Create: `web/` via `npm create vite@latest web -- --template react-ts`; add `react-router-dom`, `vitest`, `jsdom`; `web/embed.go`, `web/dist/.gitkeep`
- Create: `web/src/config.ts`, `web/src/oauth.ts`, `web/src/api.ts`, `web/src/pages/Callback.tsx`, `web/src/App.tsx`
- Modify: `cmd/pullabel/main.go` (open store, build server with `web.Dist`; on SIGTERM/SIGINT call `http.Server.Shutdown` with a 20s timeout, then close the store), `internal/httpapi/server.go` (serve UI with SPA fallback: unknown non-`/api/` paths → `index.html`)
- Test: `web/src/oauth.test.ts`, `web/src/api.test.ts`, `internal/httpapi/ui_test.go`

**Interfaces:**
- Produces (TS):
  - `getConfig(): Promise<{forge: "gitlab"; forge_url: string; client_id: string}>`
  - `startLogin(cfg, returnTo: string): Promise<void>`: creates a 64-char verifier and random state, stores them plus `returnTo` in `sessionStorage`, redirects to `${forge_url}/oauth/authorize?client_id&redirect_uri=${location.origin}/callback&response_type=code&state&scope=read_api&code_challenge&code_challenge_method=S256`
  - `completeLogin(cfg, search: string): Promise<string /*returnTo*/>`: checks state, POSTs form-encoded `client_id, code, grant_type=authorization_code, redirect_uri, code_verifier` to `${forge_url}/oauth/token`, stores `access_token` in `sessionStorage["pullabel.gitlab_token"]`, POSTs it to `/api/session`, clears verifier/state
  - `gitlabToken(): string | null`, `clearGitlabToken(): void`
  - `api.get<T>(path)`, `api.send<T>(method, path, body?)`: JSON, `credentials: "same-origin"`; 401 → throws `Unauthenticated`
- `web/embed.go`: `package web; //go:embed all:dist; var Dist embed.FS`

- [ ] **Step 1: Write failing tests:**
  - `oauth.test.ts` — `challenge is base64url sha256 of verifier` (RFC 7636 Appendix B vector: verifier `dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk` → challenge `E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM`); `completeLogin rejects mismatched state`; `completeLogin exchanges code without client secret` (mocked fetch body has no `client_secret`); `token stored only in sessionStorage` (localStorage untouched).
  - `api.test.ts` — `throws Unauthenticated on 401`; `sends Content-Type application/json on mutations`.
  - `ui_test.go` — `TestServesIndexForSPARoutes`: `/datasets/x` → index.html; `/api/nope` → 404 JSON; `/assets/app.js` served with its content type.
- [ ] **Step 2:** `cd web && npx vitest run` and `go test ./internal/httpapi/` → FAIL.
- [ ] **Step 3:** Implement. `App.tsx`: routes `/callback`, `/` (datasets), `/datasets/new`, `/datasets/:id`, `/datasets/:id/add`, `/datasets/:id/label`; a top-level guard calls `/api/me` and, on `Unauthenticated`, calls `startLogin(cfg, location.pathname)`.
- [ ] **Step 4:** `npm run build` (outputs to `web/dist`), `go build ./cmd/pullabel`, both test suites PASS.
- [ ] **Step 5:** Manual check against GitLab.com with a non-confidential OAuth app (redirect URI `http://localhost:8080/callback`, scope `read_api`) and `DATABASE_URL=sqlite:///tmp/pullabel.db`: sign-in lands on `/` and `/api/me` returns the user. Add `web/dist/*` except `.gitkeep` to `.gitignore`.
- [ ] **Step 6:** Commit `Add web app scaffold and GitLab PKCE sign-in`.

### Task 8: Browser GitLab client and token expiry handling

**Files:**
- Create: `web/src/gitlab.ts`, `web/src/sampling.ts`
- Modify: `web/src/App.tsx` (guard also catches `GitLabUnauthorized`)
- Test: `web/src/gitlab.test.ts`, `web/src/sampling.test.ts`, `web/src/App.test.tsx`

**Interfaces:**
- Produces:
  - `type MergedMR = { project_id: number; iid: number; title: string; author: {id: number; username: string}; merged_at: string; web_url: string; merge_sha: string; changes_count: string | null }`
  - `pickMergeSha(mr: {merge_commit_sha: string|null; squash_commit_sha: string|null; sha: string}): string`
  - `getProject(idOrPath: number | string): Promise<{id: number; path_with_namespace: string; web_url: string}>`
  - `findUser(username: string): Promise<{id: number; username: string} | null>` (`GET /users?username=`)
  - `listMergedMRs(projectId: number, f: {mergedAfter?: string; mergedBefore?: string; targetBranch?: string}): Promise<MergedMR[]>`: `GET /projects/:id/merge_requests?state=merged&per_page=100&page=N&order_by=updated_at` plus `updated_after=mergedAfter` and `target_branch` when set; loop until a page has fewer than 100; then filter on `merged_at` within [after, before)
  - `getMR(projectId: number, iid: number): Promise<MergedMR>`
  - `class GitLabUnauthorized extends Error`: thrown on 401; the app guard catches it, clears the token and calls `startLogin(cfg, location.pathname)`
  - `sampleAll<T>(xs: T[]): T[]`, `sampleRandom<T>(xs: T[], n: number, rand?: () => number): T[]` (Fisher–Yates, no duplicates, `n >= xs.length` returns all)
- Every GitLab request sends `Authorization: Bearer <token>` to `${forge_url}/api/v4…`; project paths are URL-encoded (`acme%2Fapi`).

- [ ] **Step 1: Write failing tests:**
  - `pickMergeSha`: merge sha wins; null merge → squash; both null → `sha`.
  - `listMergedMRs paginates until short page` (mocked pages of 100 and 5 MRs → 105 results, exactly 2 fetches).
  - `listMergedMRs filters merged_at range` (updated after, but merged before range → excluded).
  - `encodes project paths` (`getProject("acme/api")` hits `/projects/acme%2Fapi`).
  - `handles gitlab 401 by restarting login`: 401 → throws `GitLabUnauthorized`; guard test in `App.test.tsx` asserts `startLogin` called with current path and token cleared.
  - `sampleRandom`: deterministic with seeded `rand`; length `min(n, len)`; no duplicates.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** `npx vitest run` → PASS.
- [ ] **Step 5:** Commit `Add browser GitLab client and sampling`.

### Task 9: Dataset pages (list, create/edit, add MRs, export)

**Files:**
- Create: `web/src/pages/Datasets.tsx`, `web/src/pages/DatasetEdit.tsx`, `web/src/pages/AddMRs.tsx`, `web/src/styles.css`
- Test: `web/src/pages/DatasetEdit.test.tsx`, `web/src/pages/AddMRs.test.tsx`

**Interfaces:**
- Consumes: `api`, `gitlab.ts` (`getProject`, `findUser`, `listMergedMRs`), `sampling.ts`, API contract shapes.

Behavior: Datasets lists name, role, progress (`complete/items`), with "Label" link for raters and "Add MRs" / "Edit" / "Export" for owners/admins. DatasetEdit takes project paths and resolves them to IDs with `getProject` before submit (paths are not sent to the server); member users are entered as usernames and resolved with `findUser`; groups as full paths; keys as one per line (create) or add/retire/delete controls (edit). Existing project IDs are shown as paths by calling `getProject(id)`; if that fails (no access), show `project #<id>`. AddMRs: pick sources, date range, target branch, sampling `all` or `random N`, preview the count, then POST items in chunks of 1000 with `sampled_by` set accordingly, and show added/skipped totals. Export is a plain link to `/api/datasets/{id}/export`.

- [ ] **Step 1: Write failing tests** (Testing Library, mocked `api` and `gitlab`):
  - `DatasetEdit sends project ids not paths`: entering `acme/api` → POST body `source_project_ids: [42]`, body string contains no `acme/api`.
  - `DatasetEdit shows error for unknown project` (getProject 404 → inline error, no POST).
  - `AddMRs random sampling posts n items with sampled_by random`.
  - `AddMRs chunks posts at 1000`: 2500 MRs + all → 3 POSTs (1000, 1000, 500).
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** PASS.
- [ ] **Step 5:** Commit `Add dataset management pages`.

### Task 10: Labeling queue page

**Files:**
- Create: `web/src/pages/Label.tsx`, `web/src/keys.ts`
- Test: `web/src/keys.test.ts`, `web/src/pages/Label.test.tsx`

**Interfaces:**
- Consumes: `GET /queue`, `PUT …/label`, `POST …/skip`, `getMR`, `GET /api/me`, dataset `exclude_authors`.
- Produces: `shortcutFor(index: number): string | null` (`0→"1"` … `8→"9"`, otherwise null)

Behavior: fetch 20 queue items; for each, `getMR` to show title, author, merged date, changes count, and an "Open in GitLab" link (`o` key, opens `web_url` in a new tab). Active (non-retired) keys render as buttons with shortcuts `1`–`9`; `s` skips. If `exclude_authors` and `mr.author.id === me.id`, call skip automatically and move on without rendering it. If `getMR` returns 404/403 (rater can't see the project), show "You don't have access to this MR on GitLab" with a Skip button. When the queue is empty, show "Nothing left to label" with the dataset progress. Prefetch the next MR while the current one is shown. The page never shows other raters' labels (there's no endpoint for them).

- [ ] **Step 1: Write failing tests:**
  - `shortcutFor`: 0→`1`, 8→`9`, 9→null.
  - `Label pressing 2 labels with second key` (PUT body `{"key":"medium"}`, next item shown).
  - `Label auto-skips own MRs when exclude_authors` (author id = me → skip POST, item never rendered).
  - `Label shows access message on 403 from GitLab`.
  - `Label retired keys are not shown`.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** PASS.
- [ ] **Step 5:** Manual check end to end on GitLab.com: create dataset on one of your projects with keys `low/medium/high`, N=1, add 5 merged MRs, label all with keyboard, export; JSONL has 5 lines. Check the browser network panel: the Pullabel server received no MR titles.
- [ ] **Step 6:** Commit `Add keyboard-driven labeling page`.

### Task 11: Packaging, CI, README

**Files:**
- Create: `Dockerfile`, `docker-compose.yml`, `.dockerignore`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `deploy/helm/pullabel-annotate/` (Chart.yaml, values.yaml, templates: deployment, service, ingress, secret, `_helpers.tpl`, NOTES.txt)
- Modify: `README.md`, `CONTRIBUTING.md` (create: "you need a Docker-compatible runtime; on macOS, Colima works"; list the `make` targets)

Release workflow on `v*` tags: `docker/setup-qemu-action` + `docker/setup-buildx-action`, build `linux/amd64,linux/arm64` with `provenance: true` and `sbom: true`, push to `ghcr.io/digasnikas/pullabel-annotate:<version>` and `:latest`, then `cosign sign --yes ghcr.io/…@<digest>` (keyless, `id-token: write`). Helm chart: Deployment with `/healthz` liveness and `/readyz` readiness probes, `securityContext` (`runAsNonRoot: true`, `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, capabilities drop ALL), `terminationGracePeriodSeconds: 30`; Secret (or `existingSecret`) for `DATABASE_URL`; config values for every env var; image `repository`/`tag`/`digest` values; `helm template` must `fail` when `databaseUrl` starts with `sqlite` and `replicaCount > 1`. CI gains a `helm` job: `helm lint` and `helm template` with default values, plus a check that the sqlite + 3 replicas combination fails.

Dockerfile: stage 1 `node:24-alpine` runs `npm ci && npm run build` in `web/`; stage 2 `golang:1.27-alpine` copies `web/dist`, builds with `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /pullabel ./cmd/pullabel`; final `gcr.io/distroless/static-debian12:nonroot`, `EXPOSE 8080`, `ENTRYPOINT ["/pullabel"]`. Compose: `pullabel` + `postgres:17` with a volume; env from `.env`. CI on push/PR: job `go` (`go vet`, `go test -race ./...` with a `postgres:17` service and `PULLABEL_TEST_POSTGRES_URL` set), job `web` (`npm ci`, `npx vitest run`, `npm run build`), job `docker` (build only).

README changes: replace "Status: design stage" with "Status: early, GitLab only"; add a "Run it" section (create a non-confidential GitLab OAuth app with redirect `<PUBLIC_URL>/callback` and scope `read_api`, then compose up); list all env vars from Global Constraints; in Security model, say `read_api` is GitLab's narrowest scope for the MR API but covers all GET endpoints, and that the server calls only `/user` and `/groups`; add `"format":1` to the export example; note that author exclusion happens in the rater's browser (the server stores no author IDs), so it isn't enforced server-side.

- [ ] **Step 1:** Write the files. `make image` builds locally; smoke test: run it with `DATABASE_URL=sqlite::memory:` and dummy forge env, `curl :8080/healthz` → `ok`, `/readyz` → `ok`.
- [ ] **Step 2:** Optional local k8s check: `colima start --kubernetes`, `helm install` against a dev Postgres, both probes pass.
- [ ] **Step 3:** Commit `Add Docker packaging, Helm chart, CI and release workflow`.
- [ ] **Step 4:** Push the branch, open a PR; CI green on all jobs.
