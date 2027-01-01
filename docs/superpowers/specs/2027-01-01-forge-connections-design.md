# Several forge connections in one install

## Intent

One Pullabel install serves one forge today. Companies often have more: an internal GitLab and GitLab.com for partners, or GitLab and GitHub side by side. They have to run an instance and a database for each. An install should hold several forge connections, set up by whoever runs it. People sign in to the one they need and start working.

The same server should also be usable from another Go program, so Pullabel can be built into a larger site without a fork.

## Words

A **forge** in Pullabel is a *connection* to a forge: a name, an address, a sign-in app, who may sign in, and who the admins are. Two connections can point at the same address with different allowed groups, and share nothing.

## Goals

- An install can start with no forge. A server admin signs in with a password set at install, and adds, edits and removes forges in the web app. Several of the same kind are fine.
- Each forge has its own datasets, answers, history, admins and sessions. Nothing crosses from one to another.
- With one forge, nothing changes: same `.env`, same addresses, same pages.
- A Go program can import Pullabel, serve it, and manage its forges.
- The top menu can carry extra links.

## Non-goals

- Datasets that mix forges, or linking one person's accounts across forges. Someone with a GitLab and a GitHub account is two users.
- More than one server admin account, or managing server admins in the web app.
- Merging the databases of two existing installs.
- Anything about customers, plans or billing. The test for every addition: would it make sense to someone running Pullabel for their own team?

## Approaches

1. **Shared tables with a `forge_id` on each** (picked). One schema to upgrade and one connection pool, however many forges. Every query has to filter by forge, so the store makes an unfiltered call impossible to write by accident, and Postgres row-level security backs it up.
2. A Postgres schema per forge: queries stay as they are, but each upgrade runs once per forge, the schema has to be picked on every connection, and SQLite has no equivalent.
3. An instance per forge, as now: nothing to build, but each forge is another process, address and database to look after.

## Decided

- "Forge" is the only concept: no workspaces, tenants or customers in this repository.
- Forges are set up as data sources are in Grafana: by an admin, in the web app. People only sign in.
- The server admin is a login of its own, set in the configuration at install, so the first forge needs no other forge to sign in with.
- Other programs use Pullabel as a pinned Go dependency, not a fork.

The rest of this document is the builder's proposal.

## Forges

A `forges` table: `id` (random), `slug`, `name`, `kind`, `url`, `client_id`, `token_login`, `allowed_groups`, `admins`, `is_default`, `created_at`. No secrets: no forge needs one.

### The server admin

`ADMIN_PASSWORD` turns on `/admin`, where the server admin signs in. `init` generates a long random one, writes it to `.env` and prints it once. There is no default password: without `ADMIN_PASSWORD`, `/admin` and its API answer 404. The server refuses to start with one shorter than 16 characters.

- The configuration is the only place it's kept. To change it, or if it's lost, edit the setting and restart; that also ends admin sessions.
- Comparison takes constant time, failed attempts are logged and slowed down, and the password is never logged.
- The admin session is separate from forge sessions: its own cookie (`pullabel_admin`, path `/`, `SameSite=Strict`), kept as a hash in an `admin_sessions` table, for 8 hours.
- The server admin manages forges and nothing else. They aren't a user of any forge, so they see no datasets or answers. A forge's own `admins` see and manage its datasets, and can't open `/admin`.

### Adding forges in the web app

```
Forges                                      [+ Add forge]
  GitLab (internal)   gitlab.acme.internal   set in .env
  GitLab (partners)   gitlab.com             Edit  Remove

Add forge
  Type            [GitLab]
  Name            [GitLab (partners)]        address: /partners
  Forge address   [https://gitlab.com]
  Callback URL    https://pullabel.acme.com/callback  [Copy]
  Application ID  [                ]
  Who can sign in [acme/partners   ]
  Admins          [id:1234         ]
  [Test connection]   [Save]
```

- The form says how to create the sign-in app for the chosen type, with the text `forge-app` prints, and has the same validation as `.env`.
- **Test connection** runs what `check` runs for a forge. It says whether the forge answers and knows the app, never what it answered.
- Everything can be edited later except the type and address: the datasets belong to that forge.
- Removing a forge deletes its datasets, answers and sessions. The page says how many, and asks for the slug to be typed.
- Running servers pick up changes within 10 seconds.
- With no forge yet, `/` says Pullabel isn't set up and links to `/admin`.

Only the server admin's session reaches these routes. The server connects to a forge's address at sign-in, so whoever can set one can make the server call it.

### A forge in `.env`

`FORGE` and the settings beside it become optional. When set, they work as today: an install with them needs no admin and no extra step, which keeps the one-person setup and deployments configured from files. That forge is the **default** one. Its row is created or updated from `.env` at every start, and `/admin` shows it read-only, except for its name and slug.

Its kind and address can't change once set: as today, the server refuses to start instead of showing one forge's datasets under another. This replaces the `instance` table and `ClaimTenant`. Without a forge in `.env`, the first one added is the default. The default only decides where addresses without a slug go.

If `FORGE` is later taken out of `.env`, the forge stays, and can then be edited in `/admin`. The server needs a forge in `.env` or an `ADMIN_PASSWORD`, and refuses to start with neither.

`init` asks whether to set up a forge now or later in the web app.

### From the command line

`pullabel-annotate forge list|add|edit|remove` does the same as the page, with the flag names `init` uses, for scripts.

`check` reports on every forge. `sign-out` covers all forges unless given `--forge <slug>`.

## Addresses

A slug is 2 to 40 lowercase letters, digits and dashes, starting and ending with a letter or digit. Names the app uses itself are refused: `admin`, `api`, `assets`, `home`, `callback`, `signin`, `access`, `datasets`, `healthz`, `readyz`. The default forge's slug starts as its kind (`gitlab`).

| | One forge | Several |
| --- | --- | --- |
| `/` | The app, as now | Choose a forge |
| `/datasets/…` | The app, as now | Redirects to `/<default slug>/datasets/…` |
| `/<slug>/…` | Redirects to the same page without the slug | That forge's app |
| `/<slug>/api/…` | The same API | That forge's API |

So links made before the second forge was added keep working. `GET /api/…` without a slug redirects to the default forge too; other methods answer 404.

With several forges, `/` shows:

```
Sign in to
  GitLab (internal)    gitlab.acme.internal
  GitLab (partners)    gitlab.com
  GitHub               github.com
```

The server writes the base path into `index.html`, and the web app uses it for its routes and API calls. Each page is served with its own forge's Content Security Policy, so a page for one forge can't connect to another.

### Sign-in

- **One callback.** Every forge uses `<PUBLIC_URL>/callback`, so one sign-in app can serve several connections to the same address. `/callback` reads which forge the sign-in started from (kept in `sessionStorage` beside the PKCE state) and moves to `/<slug>/callback`, which has the right security policy for the token exchange. The `redirect_uri` sent to the forge stays `<PUBLIC_URL>/callback`.
- **A session per forge.** The cookie is `pullabel_session_<slug>` with the path `/<slug>`, so someone can be signed in to two at once. With one forge it stays `pullabel_session` at `/`. Going from one to several signs people out once.
- **A session only works on its forge.** The lookup includes the forge, so a cookie copied to another slug is not signed in there.
- **Browser tokens are kept per forge**, by adding the forge's ID to the `sessionStorage` keys. One forge's token is never sent to another.

## Keeping forges apart

Every table with data gets a `forge_id`: `datasets`, `label_keys`, `dataset_members`, `items`, `labels`, `skips`, `dataset_events`, `sessions`. The migration adds the column and fills it with the default forge's ID.

**First layer, the store.** Dataset and session methods move to a store scoped to one forge, `st.Forge(id)`. The unscoped store keeps only forge management, admin sessions, migrations and the hourly purge. Every query in the scoped store filters by `forge_id`.

**Second layer, Postgres.** Each of those tables has row-level security, enabled and forced, comparing `forge_id` with a setting made with `set_config(…, true)`. That lasts for one transaction, so it's safe with connection poolers, and means every scoped call runs in a transaction. Migrations and the purge use a value that stands for all forges.

Superusers bypass row-level security, and the Compose file's bundled Postgres connects as one. `check` warns about it when there's more than one forge, and the docs show how to make an ordinary role. SQLite has no second layer.

## Export

Two GitLab connections would both export `"forge": "gitlab"`, with the same project and user numbers meaning different things. Rows gain `forge_url`, and `format` becomes 4.

## Using Pullabel from Go

One public package, `github.com/DigasNikas/pullabel-annotate/annotate`. The `pullabel-annotate` program uses it too, so there's one way to start Pullabel. Roughly:

```go
app, err := annotate.New(ctx, annotate.Options{
    DatabaseURL: "postgres://…",
    PublicURL:   "https://app.example.com",
    UI:          ui,       // the built web app, an fs.FS
    Menu:        menuFor,  // func(annotate.Forge) []annotate.Link, optional
})
http.Handle("/", app.Handler())

f, err := app.AddForge(ctx, annotate.Forge{Slug: "acme", Kind: "gitlab", …})
user, forge, ok := app.User(r) // who is signed in on this request
```

- Also `Forges`, `UpdateForge`, `RemoveForge` and `Close`. Everything else stays in `internal/`.
- Embedded, every forge has its slug, however many there are, and `/` isn't served: the forge list is for the standalone program, and the host decides what its front page is.
- `/admin` is off: the host adds forges through the package, and decides which addresses are allowed.
- It never reads the environment, and logs through a logger it's given.
- Until 1.0 the package may change between minor versions, with a line in the release notes.

The built web app isn't in the repository, so a Go import alone has none. Each release attaches it as `pullabel-annotate-web_<version>.tar.gz`, covered by the signed checksums.

## Menu links

`MENU_LINKS=Handbook=https://wiki.example.com/labeling,Status=/status` adds links to the top menu, after Datasets. An address is `https://…`, `http://…` or a path on this server. Programs that embed Pullabel give a function instead, and can return different links per forge.

## Testing

- **Isolation:** two forges with the same user IDs, project IDs and MR numbers. Every dataset endpoint, called from one with the other's dataset ID, answers 404. A new dataset route without this test fails the suite.
- **Row-level security:** on Postgres, as an ordinary role, a query without a filter returns only the current forge's rows, and nothing at all with no forge set.
- **Upgrade:** databases from every earlier schema version open, and their datasets, answers and sessions belong to the default forge.
- **One forge:** the existing tests pass with the same addresses and cookie.
- **Sign-in:** the callback returns to the forge it started from, and tokens stay with their forge.
- **Admin:** every `/api/admin` route answers 404 without `ADMIN_PASSWORD`, and 401 to no session and to a forge admin's session. The admin session reads no datasets. Changing the password ends it.
- **By hand:** an install started with only `ADMIN_PASSWORD`, then two GitLab connections and one GitHub on one install.

## Order of work

Each step can be released by itself.

1. `forges` table, `forge_id`, the scoped store and row-level security. Nothing visible changes.
2. Slugs, the forge list, sign-in, the `forge` command, export format 4, docs.
3. `ADMIN_PASSWORD`, `/admin`, and `init` without a forge.
4. The `annotate` package, the web app in releases, menu links.

## Docs to change

`concepts.md` ("One instance, one forge"), `operations.md` ("One database per forge", sign-out), `configuration.md`, `forges.md`, `export-format.md`, `agents.md`, and the dev database per forge in `CONTRIBUTING.md`.
