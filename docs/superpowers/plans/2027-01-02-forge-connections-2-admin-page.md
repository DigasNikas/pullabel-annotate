# Forge Connections, Step 2: The Admin Page. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Whoever runs Pullabel adds, changes, tests and removes forges in the browser, after opening a link that `pullabel-annotate admin` prints.

**Architecture:** A link and the session it becomes are one row in a new table that belongs to no forge. The admin API calls the same `internal/manage` functions as the commands. The router serves it under `/api/admin/` and the page under `/admin`, beside the forges, with the policy of the other pages at the root.

**Tech Stack:** Go 1.27 (`net/http`, pgx, modernc SQLite), React 19 with react-router 7, Vitest.

**Spec:** `docs/superpowers/specs/2027-01-01-forge-connections-design.md`, mostly "Managing forges" and "The server admin". This is step 2 of its order of work. Turning the page off (for the Go package), the web app in releases and menu links are step 3.

## Global Constraints

- No password and no new setting. `init` asks nothing new.
- A link works once, within 10 minutes. A session lasts 8 hours. The token is 16 random bytes in hex. The database has SHA-256 hashes only.
- The cookie is `pullabel_admin`: `HttpOnly`, `SameSite=Strict`, path `/api/admin`, `Secure` when `PUBLIC_URL` is https.
- The server admin sees no datasets or answers. A forge's admins don't get into the admin page.
- What a connection test says never includes what the forge answered.
- No upgrade path, aliases or fallbacks for what 0.7 did. No new dependencies.
- The word is "forge" everywhere. No tenant, workspace or customer, in code or docs.
- SQLite and Postgres both pass every store test.
- Everything runs in containers: `make go-test`, `make web-test`, `make web-lint`, `make web-build`.
- Failing test first. Commits carry no AI attribution. Push nothing until asked.

## Review Focus

1. The same link opened twice: a double click, a reload, the Back button. A browser that's signed in shows the forges all the same. Any other says the link is used and how to make another. (Task 5)
2. Pullabel opened at another address than `PUBLIC_URL`, such as `127.0.0.1`. The page says which address to use, and the link isn't spent. (Tasks 4 and 5)
3. A forge changed by a command while its form is open. Saving a new name doesn't bring back the groups from before. (Task 6)
4. The session runs out while a form is being filled in. Saving says so and how to go on, and what was typed stays. (Task 6)
5. A name that makes no good address: in Cyrillic or Chinese, one letter long, or "Admin". The form asks for one, or says what's wrong with it. (Task 6)

## Files

These are new. Each task lists what it changes.

| File | Responsibility |
| --- | --- |
| `internal/store/admin.sql` | Migration 2: the table `admin_sessions` |
| `internal/store/admin.go` | Links and sessions in the database |
| `internal/auth/admin.go` | Making a link, signing in with it, signing out, requiring a session |
| `cmd/pullabel-annotate/admin.go` | The `admin` command, and what a server with no forge logs |
| `internal/manage/testdata/forges.json` | Forges to add and why some are refused, for the command's tests and the API's |
| `internal/httpapi/admin.go` | The admin API |
| `web/src/admin.ts` | Its client, and messages in the form's words |
| `web/src/pages/Admin.tsx` | `/admin`: getting in, the header, the list |
| `web/src/pages/AdminForge.tsx` | `/admin/add` and `/admin/edit/<slug>` |
| `web/src/styles/admin.css` | What the app's other styles don't cover |

---

### Task 1: Links and sessions for the server admin

**Files:** Create `internal/store/{admin.sql,admin.go,admin_test.go}`, `internal/auth/{admin.go,admin_test.go}`. Modify `internal/store/store.go` (`migrations`), `sessions.go` (`DeleteExpiredSessions`), `helpers_test.go`.

**Interfaces, produces:**

```sql
-- How whoever runs the server gets to the admin page: a link that works once,
-- and the session it turns into. id is the SHA-256 of the link's token, then of
-- the cookie's value. They're no forge's, so there's no forge_id.
CREATE TABLE admin_sessions (
    id         TEXT PRIMARY KEY,
    link       INTEGER NOT NULL, -- 1 until it's opened
    expires_at TEXT NOT NULL
);
```

```go
package store

func (s *Store) AddAdminLink(ctx, token string, expires time.Time) error
func (s *Store) OpenAdminLink(ctx, token, session string, now, expires time.Time) error // ErrNotFound: unknown, used or too old
func (s *Store) AdminSession(ctx, session string, now time.Time) error                  // ErrNotFound: it isn't one, or not any more
func (s *Store) DeleteAdminSession(ctx, session string) error
func (s *Store) DeleteAdminSessions(ctx) (int64, error) // unopened links too; returns how many sessions there were

package auth

const AdminCookieName = "pullabel_admin"

func AdminLink(ctx, st *store.Store, publicURL string, now time.Time) (link string, expires time.Time, err error)
func NewAdmin(cfg config.Config, st *store.Store, now func() time.Time) *Admin
func (a *Admin) Login(w, r)                             // {"token": "…"}: 204 and the cookie, or 401
func (a *Admin) Logout(w, r)                            // 204
func (a *Admin) Require(next http.Handler) http.Handler // 401 without a session
```

When the database fails, `Login` and `Require` log it and answer 500 `internal`. A 401 would have people make links for nothing.

`OpenAdminLink` is a single `UPDATE` of `id`, `link` and `expires_at`, where the token's hash matches, `link` is 1 and the row hasn't expired. Of two at once, the second changes no row.

- [ ] **Step 1: Write failing tests.** `tables` in `helpers_test.go` leaves `admin_sessions` out, as it does `schema_version`: it's no forge's. The store tests use `eachStore`.
  - `TestAdminLinkWorksOnce`: eight goroutines open one link, each with a session value of its own. One gets nil and seven `ErrNotFound`. Only the first one's session is good, and no longer at the moment it expires.
  - `TestAdminLinkExpires`: a nanosecond before it expires the link works. At that moment it's `ErrNotFound`.
  - `TestLinkIsNoSession`: an unopened link's token is no session, and a session's value opens nothing.
  - `TestAdminSecretsAreHashed`: no `id` in the table is the token or the session's value.
  - `TestDeleteAdminSessions`: with two sessions, one link and a forge's session, it returns 2 and leaves the forge's. `TestDeleteExpiredSessions` gains an expired link and an expired admin session, which go and are counted, and a good one of each, which stay.
  - `TestAdminSignIn`, in `auth`: the link matches `^https://pullabel\.example\.com/admin#[0-9a-f]{32}$`. Its token gives 204 and one cookie, with the attributes above and `Expires` in 8 hours, that `Require` lets through. The same token again is 401 with no cookie. After `Logout`, `Require` answers 401. A body with no token is 400. With the database closed, `Login` and `Require` answer 500.
  - `TestForgeSessionIsNoAdmin`: the value of a forge admin's session, sent as `pullabel_admin`, is 401.
- [ ] **Step 2:** `make go-test`. Expected: build failure, `undefined: AdminLink` among others.
- [ ] **Step 3: Implement.** `admin.sql` is the second entry of `migrations`.
- [ ] **Step 4:** `make go-test`. Expected: pass, on both databases.
- [ ] **Step 5:** Commit `A link that signs the server's admin in, once`.

### Task 2: The `admin` command

**Files:** Create `cmd/pullabel-annotate/{admin.go,admin_test.go}`. Modify `main.go` (`usage`, `dispatch`, `run`), `signout.go`, `init.go` (`nextSteps`), `check.go`, their tests, and the list of commands in `docs/install.md`, which a test compares with `usage`.

**Interfaces, consumes:** `auth.AdminLink`, `Store.DeleteAdminSessions`. **Produces:** `pullabel-annotate admin [--json]`, which prints

```
Open this in your browser. It works once, within 10 minutes, and signs you in for 8 hours:

  https://pullabel.example.com/admin#8c1f0a52e6d94b7f3a60c2de915b4477
```

or `{"url": "…", "expires_at": "2027-01-02T10:10:00Z"}`, and

```go
func logFirstSteps(ctx context.Context, st *store.Store, cfg config.Config) // nothing, once there's a forge
```

- In local mode (`cfg.Local`) `logFirstSteps` logs `no forge yet: this opens the page to add one. It works once, within 10 minutes`, with `open=<link>`. Otherwise it logs `no forge yet: this prints a link to the page to add one`, with `command="<commandName()> admin"`, and makes no link. `run` calls it once it has logged where it listens, so it's the last line. If it can't make the link it logs that, and the server goes on.
- `sign-out --all` without `--forge` ends admin sessions and links too. It prints `everyone: signed out of 1 session on the admin page`, and has `{"admin": true, "sessions": 1}` in `signed_out`.
- `init` ends with how to start Pullabel, as now, then this for everyone. The `forge` commands and what depended on local mode go.

  ```
  Then connect the GitLab, GitHub, Gitea or Forgejo that people sign in with, on
  the admin page. This prints a link to it:
    npx pullabel-annotate admin

  Pullabel is at https://pullabel.acme.com
  ```

- `check` with no forges: `no forges yet, so nobody can sign in: <commandName()> admin prints a link to the page to add one`.
- `usage`, after `init`:

  ```
    pullabel-annotate admin   print a link to the admin page, where forges are
                              added and changed in the browser. It works once,
                              within 10 minutes
  ```

  The entry for `sign-out` ends with `--all alone ends the admin page's too`, and the line on `--json` names `admin`.

- [ ] **Step 1: Write failing tests.**
  - `TestAdminCommand`: the text above, and a token that `OpenAdminLink` takes in the same database. A second run prints another link, and both work. `--json` has both fields. `admin now` fails with `admin: unexpected "now"`.
  - `TestFirstSteps`, with slog writing to a buffer: a link that opens in local mode, the command and no `#` with a `PUBLIC_URL`, and nothing once there's a forge.
  - `TestSignOut` and `TestSignOutOneForge`: `--all` ends an admin session and an unopened link. `--all --forge acme`, and a username, leave them.
  - The `init` tests expect `admin`, as each way of installing runs it, and no `forge add`. `TestCheckWarns` expects `admin` too.
- [ ] **Step 2:** `make go-test`. Expected: `unknown command "admin"`, and a build failure for `logFirstSteps`.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `make go-test`. Expected: pass.
- [ ] **Step 5:** Commit `pullabel-annotate admin prints a link to the admin page`.

### Task 3: One description of a forge, for the command and the page

**Files:** Modify `internal/forge/conn.go`, `internal/manage/{manage,app,probe}.go`, `cmd/pullabel-annotate/{forge,signout}.go`, and tests. Create `internal/manage/testdata/forges.json`.

**Interfaces, produces:**

```go
package manage

// Forge is a connection as data: what --json prints and the page reads.
type Forge struct {
    forge.Conn
    Address string `json:"address"` // where people open it
}
func (m *Manager) Describe(c forge.Conn) Forge // its lists are [], never null

// Refused is an error about what was asked for, in words for whoever asked: a
// rule the forge breaks, or a slug that's taken or isn't there. Any other error
// is Pullabel's own trouble.
type Refused struct{ Why string; Err error } // Error is Why, Unwrap is Err

func (m *Manager) TestConn(ctx, c forge.Conn) ([]Result, error) // one that may not be stored: kind, url and client ID are enough
func (m *Manager) SignOut(ctx, slug, username string) (int64, error) // "": everyone
func AppFor(kind, url, publicURL string) (AppSpec, error) // now checks the kind and address itself
```

- `forge.Conn` and `manage.Changes` get JSON names: `slug`, `name`, `kind`, `url`, `client_id`, `token_login`, `allowed_groups`, `admins`. `ID` is left out (`json:"-"`). `forgeData` in `forge.go` goes, and what `--json` prints stays the same.
- What `Validate`, `CheckKind` and `CheckURL` say, and a slug that's taken or unknown, comes back as `Refused` from every function of `manage`. For an unknown slug, `Err` is `store.ErrNotFound`. The messages name a setting by its flag, and the page puts its own label there. One changes, to read well with either: `--client-id or --token-login is required: an app to sign in with, or personal access tokens`. The others stay.
- `AppSpec.Note` loses the sentences that name flags. `String()`, which only the command uses, ends with them.
- `Test(ctx, slug)` finds the forge and calls `TestConn`. `sign-out` uses `SignOut`.

`forges.json` is a list of `{"what", "forge", "stored", "refused"}`. `stored` is there when tidying up changes something, `refused` is the whole message:

| What | Refused |
| --- | --- |
| GitLab with its app; GitHub with tokens and no address; Forgejo with tokens, open to `*` | |
| spaces around values, capitals in the host, a slash at the end, an empty group | |
| no name | `--name is required` |
| slug `a`; slug `admin`; slug `taken`, which there is one of | each rule's message |
| kind `bitbucket`; an address with a password in it | each rule's message, without the address |
| no app and no tokens; Forgejo with an app | each rule's message |
| nobody allowed; `*` beside a group; admin `id:abc` | each rule's message |

- [ ] **Step 1: Write failing tests.**
  - `TestCommandAddsWhatThePageDoes`, in `cmd`: for each case, in a database with one forge `taken`, `forge add` with the case as options prints exactly `refused`, or stores `stored`. Task 4 has its twin.
  - `TestRefused`: every refusal is a `Refused`, a closed database's error isn't, and an unknown slug `Is` `store.ErrNotFound`.
  - `TestTestConn`: the cases of `TestProbeOAuthForges`, for a connection that isn't stored. Nothing is stored after.
  - `TestAppFor`: no note has `--` in it, and `String()` still says `--client-id`, or `--token-login` for Forgejo. A kind `bitbucket` and an address `gitlab.acme.com` are refused.
- [ ] **Step 2:** `make go-test`. Expected: build failure.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `make go-test`. Expected: pass, with `TestForgeJSON` unchanged.
- [ ] **Step 5:** Commit `One description of a forge, for commands and the admin page`.

### Task 4: The admin API

**Files:** Create `internal/httpapi/{admin.go,admin_test.go}`. Modify `router.go`, `router_test.go`, `dev/smoke.sh`, and the comment on `pullabel-command` in `web/index.html`.

**Interfaces, consumes:** `auth.Admin`, `auth.AdminLink`, `manage` as Task 3 leaves it. **Produces:**

| Request | Body | Answer |
| --- | --- | --- |
| `POST /api/admin/session` | `{"token"}` | 204, or 401 |
| `DELETE /api/admin/session` | | 204 |
| `GET /api/admin/forges` | | `{"forges": [Forge]}` |
| `POST /api/admin/forges` | a `forge.Conn` | 201, `Forge` |
| `GET /api/admin/forges/{slug}` | | `Forge` with `datasets`, `answers`, `sessions` |
| `PATCH /api/admin/forges/{slug}` | `manage.Changes` | `Forge` |
| `DELETE /api/admin/forges/{slug}` | | 204 |
| `DELETE /api/admin/forges/{slug}/sessions` | | `{"sessions": 3}` |
| `POST /api/admin/test` | `{"kind", "url", "client_id"}` | `{"checks": [Result]}` |
| `POST /api/admin/app` | `{"kind", "url"}` | `AppSpec` |

- All but the first need a session. All go through `originGuard`, and answer errors as `{"error": "…"}`: 400 with the message for a `Refused`, or 404 when it's about a slug that isn't there. Anything else is 500 `internal`, and logged. Unknown addresses under `/api/admin` are 404 `not_found`.
- `app` is a `POST` so that an address with a password in it, pasted by mistake, ends up in no log.
- After a change, this server reads the forges again at the next request instead of waiting out the 10 seconds. A read that began before the change doesn't count, even if it ends after: it may have missed it.
- Signing in logs `admin signed in`. Each change logs `forge added`, `forge changed`, `forge removed` (with what went) or `forge signed out`, with the slug.
- `/admin` and `/admin/…` serve the web app with an empty base and the root policy. `setupPage` becomes `adminPage`: the only page with the command, always, since telling how to get in is what it's for.
- `/` with no forge redirects to `/admin`, with `?choose` too.

- [ ] **Step 1: Write failing tests.** Routes are registered on a `routeMux`, so a test can go through them. A helper `openAdmin(t, ts, st) *client` signs in with a link.
  - `TestAdminNeedsAnAdmin`: every route but the first answers 401 without a cookie, with a forge admin's session value as `pullabel_admin`, and with an unopened link's token.
  - `TestAdminReadsNoDatasets`: with the admin's cookie, `/acme/api/me` and `/acme/api/datasets` are 401.
  - `TestAdminManagesForges`: add, list, read with counts, change the name (groups and admins stay), change the slug, sign everyone out, remove, and 404 after. Without moving the clock, `/acme/api/config` is there right after adding, moves with the slug, and is gone after removing.
  - `TestChangeDuringARead`: with `rt.read` held up, a forge is added through the API and the read let go. The next request finds the forge.
  - `TestPageAddsWhatTheCommandDoes`: `forges.json` again, through `POST /api/admin/forges`.
  - `TestAdminErrors`: an unknown slug is 404 `there's no forge "nobody"`, an unknown field (`url` in a `PATCH`) 400 `invalid`, and a closed database 500 with nothing but `internal`.
  - `TestAdminFromAnotherAddress`: a token sent with `Origin: http://127.0.0.1:8080` is 403 with the address to use, and works after that from the right one.
  - `TestAdminTestKeepsTheAnswerBack`: with a forge that answers `s3cret`, no answer of `/api/admin/test` has it.
  - `TestRoot` and `TestFiles` change as above. `TestPageHasTheCommandUntilThereIsAForge` becomes `TestOnlyTheAdminPageHasTheCommand`.
  - `dev/smoke.sh`: `/` is `302 $at/admin` at first. The forge is added through the API, with a link from `admin --json`, and `/` leads to it without waiting.
- [ ] **Step 2:** `make go-test`. Expected: the new tests fail with 404s.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `make go-test`, then `make smoke`. Expected: pass, and every line of the smoke test `ok`.
- [ ] **Step 5:** Commit `An API for the admin page`.

### Task 5: The admin page: getting in, and the list

**Files:** Create `web/src/admin.ts`, `web/src/pages/{Admin.tsx,Admin.test.tsx}`, `web/src/styles/admin.css`. Modify `App.tsx` (a route `/admin/*` at the root), `pages/Forges.tsx` (its text for no forges goes: the server doesn't show it then), `base.ts` (the comment on `command`), `styles/index.css`, and tests.

**Interfaces, consumes:** Task 4's table, `command()` from `base.ts`. **Produces:**

```ts
export type Kind = Config["forge"];
export type AdminForge = { slug: string; name: string; kind: Kind; url: string; client_id: string; token_login: boolean;
  allowed_groups: string[]; admins: string[]; address: string };
export type Counts = { datasets: number; answers: number; sessions: number };
export type Check = { name: string; status: "ok" | "warn" | "fail" | "skip"; detail: string };
export type AppSpec = { no_app?: boolean; app?: string; page?: string; fields?: { name: string; value: string }[]; note?: string };
export const admin: { open, signOut, forges, forge, add, edit, remove, signEveryoneOut, test, app } // one for each row of Task 4's table
```

`Admin` takes the token from the address, clears it, and opens the link. Whatever comes of that, it then asks for the forges: with them it shows the pages, and on a 401 how to get in:

> **Admin**
>
> The forges people sign in with are set up here, by whoever runs this server. Run this where it runs, and open the link it prints: `npx pullabel-annotate admin`

After a link that was refused, that starts with `That link has been used, or is more than 10 minutes old.` Any other error is shown as it is.

The header has `Admin` where a forge's name goes, and `Sign out`. `Pullabel Annotate` in it is a plain link to `/`, not a router one: the server knows where that leads. The list is headed `Forges`, with a button `+ Add forge`, and has each forge's name, host, address (a link to it) and `Edit`. With none it says `No forges yet. Add the GitLab, GitHub, Gitea or Forgejo that people sign in with.`

- [ ] **Step 1: Write failing tests**, through `App` at `/admin#<token>` with `serveUnder("", "npx pullabel-annotate")`.
  - Inside `StrictMode`, the token is posted once, the address has no `#` by then, and the forges show.
  - A used link: with a session, the forges show. Without one, the text above, with the command.
  - Without a token or a session, the text without its first sentence, and nothing is posted.
  - A 403 shows the server's sentence, and not that the link was used.
  - `Sign out` sends `DELETE /api/admin/session` and shows how to get in.
  - Two forges give two rows, each with a link to its address and to `/admin/edit/<slug>`. None gives the text above.
- [ ] **Step 2:** `make web-test`. Expected: the new tests fail.
- [ ] **Step 3: Implement.** The list has the look of `.forges`.
- [ ] **Step 4:** `make web-test web-lint web-build`. Expected: pass.
- [ ] **Step 5:** Commit `The admin page: get in with a link, and see the forges`.

### Task 6: Adding, changing and removing a forge

**Files:** Create `web/src/pages/{AdminForge.tsx,AdminForge.test.tsx}`. Modify `admin.ts` (and a test for it), `Admin.tsx`, `styles/admin.css`.

**Interfaces, consumes:** `admin` and its types from Task 5. **Produces:**

```ts
export function slugFrom(name: string): string                  // the address the form suggests, "" if the name gives none
export function inWords(message: string, kind: Kind): string    // the form's labels for the flags, and for "slug" at the start
export function explain(error: unknown, kind: Kind): string     // what the page says for an error
```

`explain` gives the server's message through `inWords`. For `internal` it's `Something went wrong on the server. Its log says what.` For a 401 it's `Your sign-in has ended. Make a new link with “npx pullabel-annotate admin”, open it in another tab, then try again here.`, with this server's command. That's for what people do on the page. Loading one without a session shows how to get in, as in Task 5.

The form, built with `Section` in the layout of the dataset form (`.dataset-page`, `.dataset-form`):

| Label | Setting | Notes |
| --- | --- | --- |
| Type | `kind` | GitLab, GitHub, Gitea, Forgejo |
| Forge address | `url` | `https://gitlab.com`, `https://github.com`, `https://gitea.com` or `https://codeberg.org` for the type, until someone types another |
| Name | `name` | |
| Address | `slug` | After `<origin>/`. `slugFrom(name)` until someone types another |
| Application ID (GitLab), Client ID (GitHub, Gitea) | `client_id` | Above it, how to make the app, from `admin.app`, asked again when the type changes or the forge's address loses focus. If that address is refused, why it is stands there instead. Values that are addresses have a Copy button, where the browser can copy. Not with Forgejo |
| Let people sign in with a read-only personal access token | `token_login` | A tick. Always on with Forgejo |
| Who can sign in | `allowed_groups` | With commas. Says what a group is called there (`terms`), and that `*` is anyone with an account |
| Admins | `admins` | With commas. Says why `id:1234` is safer than a username |

- `Test connection` sends what's in the form now, and lists each check's status and detail.
- `Add forge` sends all eight settings, once however often it's clicked, and goes to the list, which has the forge.
- On `/admin/edit/<slug>`, type and forge address are text: `They can't change: the datasets here belong to that forge.` `Save changes` sends only what was changed since the page loaded or last saved, stays on the page and says `Saved.` Once the address differs, this is under it: `Old links to /acme stop working, and everyone on it signs in again (it ends 5 sessions).` Saving that replaces the page's own address.
- Below the form, `Sign everyone out`: `People keep the access they signed in with until they sign in again. After taking away a group or an admin, sign everyone out to make that count now.` It then says `Signed out of 5 sessions.`
- Last, `Remove forge…`, as deleting a dataset works. It reads the counts when it's pressed: `This deletes 3 datasets, 412 answers and 5 sessions. There's no way back.` The button `Remove acme for good` waits for the slug to be typed, and leads to the list.

- [ ] **Step 1: Write failing tests.**
  - `slugFrom`: `GitLab (partners)` is `gitlab-partners`, `Développement` is `developpement`, `- R&D -` is `r-d`, 60 letters give 40, and `Отдел` and `内部` give `""`.
  - `inWords`, for GitLab: `--client-id or --token-login is required: …` starts with `“Application ID” or “Let people sign in with a read-only personal access token” is required`, `slug must be …` with `“Address” must be`, and every option of `forge add` has a label.
  - Adding GitLab: the type fills in the forge's address, the name suggests the address until it's typed, the Redirect URI can be copied, and `POST` has exactly the eight settings, groups as a list. Two clicks send one. Forgejo has no field for an app and sends `"client_id": ""` and `"token_login": true`.
  - A name `Отдел` leaves Address empty and required. `slug can't be "admin": Pullabel uses that address itself` shows with the form's word, and the form keeps what was typed.
  - A 401 on saving shows the sentence above, and the form keeps what was typed. Saving again after that works.
  - Editing only the name sends `{"name": "…"}` and nothing else, whatever the groups are by then. Changing the name back after that sends the old one. A new address shows the warning before saving.
  - `Test connection` sends the client ID in the form, not the stored one.
  - Removing: the button waits for the exact slug, and the counts are those at that moment. Signing everyone out says how many.
- [ ] **Step 2:** `make web-test`. Expected: the new tests fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `make web-test web-lint web-build`. Expected: pass.
- [ ] **Step 5:** Commit `Add, change and remove forges on the admin page`.

### Task 7: Deployment and docs

**Files:** `deploy/helm/pullabel-annotate/templates/NOTES.txt`, `deploy/systemd/pullabel-annotate.env`, `.env.example`, `docker-compose.yml` and its copy `cmd/pullabel-annotate/compose.yml` (the comment at the top), `dev/{image-smoke,helm-check}.sh`, `README.md`, `CONTRIBUTING.md`, `npm/pullabel-annotate/README.md`, `web/src/pages/Home.tsx`, `docs/{agents,concepts,configuration,forges,install,operations}.md`.

- Everywhere, the first way to connect a forge is the admin page: start Pullabel, run `admin`, open the link. The `forge` commands come second, for scripts and agents, and keep their reference in `forges.md`.
- The README, the npm page and the website try it with `npx pullabel-annotate` alone: its last line is the link. They say that ticking personal access tokens saves creating an app first.
- `install.md` gives the `admin` command for each way of installing. `docker exec` and `kubectl exec` need no `-it` for it.
- `operations.md`, Sessions and access: how the link works, 10 minutes and 8 hours, who can make one, that a team's server never logs one, and that `sign-out --all` ends admin sessions. Logs: signing in to the admin page, and every change to a forge. Troubleshooting: a link that's used or too old, and a page opened at another address than `PUBLIC_URL`. `/` with no forge leads to `/admin`.
- `concepts.md`, in the security model: the server admin, who manages forges and sees no datasets.
- `agents.md` keeps the commands, and says that the person can do steps 3 and 4 on the admin page instead: give them the link, don't open it.
- The chart's notes show `admin`. No new values.

- [ ] **Step 1: Change the scripts first.** `dev/image-smoke.sh` keeps `forge add`, and checks that the log has the `admin` command and no `/admin#`. `dev/helm-check.sh` looks for `^ *$command admin$` in the notes. Run `dev/helm-check.sh`. Expected: fails.
- [ ] **Step 2: Change the files**, then run `dev/helm-check.sh`, and `make image && dev/image-smoke.sh`. Expected: every line `ok`.
- [ ] **Step 3: Change the docs.** Then this prints nothing:

  ```bash
  git grep -nE 'from the command line|[Nn]o forge is set up yet' -- docs README.md npm web ':!docs/superpowers'
  ```

- [ ] **Step 4:** `make go-test web-test web-lint`. Expected: pass.
- [ ] **Step 5:** Commit `The admin page in deployment and docs`.

### Task 8: Try it for real

- [ ] **Step 1:** Build the program for this machine, in the Go container with `GOOS` and `GOARCH` set, and start it as someone would for the first time: no `PUBLIC_URL`, an empty `PULLABEL_DATA`. Open the link in its last line.
- [ ] **Step 2:** Add GitLab.com with its app, testing the connection first, GitLab.com again with personal access tokens, and GitHub.com. Open each from the list right away, and sign in to one.
- [ ] **Step 3:** With that form open, run `forge edit gitlab --admins id:1`, then save a new name on the page. `forge list` shows both changes.
- [ ] **Step 4:** Open the link again in that browser, and in a private window. Run `sign-out --all`, then save something on the page.
- [ ] **Step 5:** Change a slug, sign everyone out, remove a forge. Look at each page light and dark, 1280 and 375 pixels wide, and use the form with the keyboard alone.
- [ ] **Step 6:** The team's way, in an empty folder: `init --compose`, then what it says, with `PULLABEL_IMAGE` set to the image from `make image`. The log has the command and no link, and the command's link works.
- [ ] **Step 7:** Report what passed and failed before fixing anything.
