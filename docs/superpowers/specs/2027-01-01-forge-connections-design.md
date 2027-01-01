# Several forge connections in one install

## Intent

One Pullabel install serves one forge today. Companies often have more: an internal GitLab and GitLab.com for partners, or GitLab and GitHub side by side. They have to run an instance and a database for each. An install should hold several forge connections, set up by whoever runs it. People sign in to the one they need and start working.

The same server should also be usable from another Go program, so Pullabel can be built into a larger site without a fork.

## Words

A **forge** in Pullabel is a *connection* to a forge: a name, an address, a sign-in app, who may sign in, and who the admins are. Two connections can point at the same address with different allowed groups, and share nothing.

## Goals

- An operator adds, lists, edits and removes forges. Several of the same kind are fine.
- Each forge has its own datasets, answers, history, admins and sessions. Nothing crosses from one to another.
- With one forge, nothing changes: same `.env`, same addresses, same pages.
- A Go program can import Pullabel, serve it, and manage its forges.
- The top menu can carry extra links.

## Non-goals

- Datasets that mix forges, or linking one person's accounts across forges. Someone with a GitLab and a GitHub account is two users.
- Managing forges in the web app.
- Merging the databases of two existing installs.
- Anything about customers, plans or billing. The test for every addition: would it make sense to someone running Pullabel for their own team?

## Approaches

1. **Shared tables with a `forge_id` on each** (picked). One schema to upgrade and one connection pool, however many forges. Every query has to filter by forge, so the store makes an unfiltered call impossible to write by accident, and Postgres row-level security backs it up.
2. A Postgres schema per forge: queries stay as they are, but each upgrade runs once per forge, the schema has to be picked on every connection, and SQLite has no equivalent.
3. An instance per forge, as now: nothing to build, but each forge is another process, address and database to look after.

## Decided

- "Forge" is the only concept: no workspaces, tenants or customers in this repository.
- Operators set forges up; people only sign in.
- Other programs use Pullabel as a pinned Go dependency, not a fork.

The rest of this document is the builder's proposal.

## Forges

A `forges` table: `id` (random), `slug`, `name`, `kind`, `url`, `client_id`, `token_login`, `allowed_groups`, `admins`, `is_default`, `created_at`. No secrets: no forge needs one.

The forge in `.env` is the **default** one. At startup its row is created, or updated from `.env` (client ID, groups, admins, token sign-in), so `.env` stays the place to change it. Its kind and address can't change once set: as today, the server refuses to start instead of showing one forge's datasets under another. This replaces the `instance` table and `ClaimTenant`.

Other forges are managed with a command:

```
pullabel-annotate forge list
pullabel-annotate forge add partners --name "GitLab (partners)" \
    --forge gitlab --forge-url https://gitlab.com \
    --client-id <id> --allowed-groups acme/partners [--admins id:1234] [--token-login]
pullabel-annotate forge edit partners --allowed-groups acme/partners,acme/vendors
pullabel-annotate forge remove partners
```

- Flags have the names and rules `init` uses, and the same validation as `.env`.
- `edit` can change anything but the kind and address. For the default forge it changes only the name and slug; the rest belongs to `.env`, and the command says so.
- `remove` deletes the forge's datasets, answers and sessions. It prints what will go and asks for the slug to be typed, or takes `--yes`. The default forge can't be removed.
- Running servers pick up changes within 10 seconds.
- There is deliberately no HTTP route for any of this. The server connects to a forge's address at sign-in, so whoever can set one can make the server call it.

`check` reports on every forge. `sign-out` covers all forges unless given `--forge <slug>`.

## Addresses

A slug is 2 to 40 lowercase letters, digits and dashes, starting and ending with a letter or digit. Names the app uses itself are refused: `api`, `assets`, `home`, `callback`, `signin`, `access`, `datasets`, `healthz`, `readyz`. The default forge's slug starts as its kind (`gitlab`).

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

**First layer, the store.** Dataset and session methods move to a store scoped to one forge, `st.Forge(id)`. The unscoped store keeps only forge management, migrations and the hourly purge. Every query in the scoped store filters by `forge_id`.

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
- Without a default forge, every forge has its slug, however many there are, and `/` isn't served: the forge list is for the standalone program, and the host decides what its front page is.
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
- **By hand:** two GitLab connections and one GitHub on one install.

## Order of work

Each step can be released by itself.

1. `forges` table, `forge_id`, the scoped store and row-level security. Nothing visible changes.
2. Slugs, the forge list, sign-in, the `forge` command, export format 4, docs.
3. The `annotate` package, the web app in releases, menu links.

## Docs to change

`concepts.md` ("One instance, one forge"), `operations.md` ("One database per forge", sign-out), `configuration.md`, `forges.md`, `export-format.md`, `agents.md`, and the dev database per forge in `CONTRIBUTING.md`.
