# Several forge connections in one install

## Intent

One Pullabel install serves one forge today. Companies often have more: an internal GitLab and GitLab.com for partners, or GitLab and GitHub side by side. They have to run an instance and a database for each. An install should hold several forge connections, set up by whoever runs it. People sign in to the one they need and start working.

The same server should also be usable from another Go program, so Pullabel can be built into a larger site without a fork.

Nobody uses Pullabel yet, so this design breaks whatever it likes: there is no upgrade path, and no rule exists only to keep old behavior.

## Words

A **forge** in Pullabel is a *connection* to a forge: a name, an address, a sign-in app, who may sign in, and who the admins are. Two connections can point at the same address with different allowed groups, and share nothing.

## Goals

- Every install starts with no forge. A server admin adds, edits and removes them, in the web app or from the command line. Several of the same kind are fine.
- Each forge has its own datasets, answers, history, admins and sessions. Nothing crosses from one to another.
- One forge and ten work the same way: same addresses, same cookies, same rules.
- A Go program can import Pullabel, serve it, and manage its forges.
- The top menu can carry extra links.

## Non-goals

- Upgrading databases, settings or links from 0.6 and earlier.
- Datasets that mix forges, or linking one person's accounts across forges. Someone with a GitLab and a GitHub account is two users.
- Accounts for server admins. Whoever can run Pullabel's commands is one.
- Anything about customers, plans or billing. The test for every addition: would it make sense to someone running Pullabel for their own team?

## Approaches

1. **Shared tables with a `forge_id` on each** (picked). One schema to upgrade and one connection pool, however many forges. Every query has to filter by forge, so the store makes an unfiltered call hard to write by accident, and Postgres row-level security backs it up.
2. A Postgres schema per forge: queries stay as they are, but each upgrade runs once per forge, the schema has to be picked on every connection, and SQLite has no equivalent.
3. An instance per forge, as now: nothing to build, but each forge is another process, address and database to look after.

## Decided

- "Forge" is the only concept: no workspaces, tenants or customers in this repository.
- Forges are set up as data sources are in Grafana: by an admin, in the web app. People only sign in.
- The server admin signs in with a link that a command prints. The first forge needs no other one to sign in with, and there's no password to make, store or lose.
- Everything about forges lives in the database. The configuration has no forge settings, and `init` doesn't ask about forges.
- Most of what the admin page does, a command does too.
- Other programs use Pullabel as a pinned Go dependency, not a fork.
- Breaking changes are free.

The rest of this document is the builder's proposal.

## Managing forges

A forge has a `slug`, `name`, `kind`, `url`, `client_id`, `token_login`, `allowed_groups` and `admins`. No secrets: no forge needs one.

| | Admin page | Command |
| --- | --- | --- |
| List | Forges | `forge list` |
| Add | + Add forge | `forge add <slug> --name … --kind … --url … --client-id … --allowed-groups …` |
| Change | Edit | `forge edit <slug> …` |
| Remove | Edit, Remove forge, then type the slug | `forge remove <slug>`, then type the slug, or `--yes` |
| Test | Test connection | `forge test <slug>` |
| How to make its sign-in app | On the form | `forge app --kind …` |
| End sessions | Edit, Sign everyone out | `sign-out --forge <slug> <username>…` or `--all` |

Both, and the Go package, call the same functions, so rules and messages are the same everywhere. Every command takes `--json`. The command works on the database directly and needs no sign-in: whoever can run it already has the configuration.

- **Who can sign in** has to be filled in. Anyone with an account on the forge is a choice to make (`*`), not the default.
- The kind and address can't change later: the datasets belong to that forge.
- The slug can change, but it's the forge's address: old links stop working and everyone on it signs in again. Both ways say so first.
- Removing a forge deletes its datasets, answers and sessions. Both ways say how many first.
- Testing says whether the forge answers and knows the app, never what it answered.
- Saving on the page sends only what was changed there, so it doesn't undo what a command changed meanwhile.
- Running servers pick up changes within 10 seconds. The one that a change was made on has it at once, so where there's one server, a new forge's address works right away.

```
Forges                                                   [+ Add forge]
  GitLab (internal)   gitlab.acme.internal   /internal          Edit
  GitLab (partners)   gitlab.com             /gitlab-partners   Edit

Add forge
  Type             [GitLab]
  Forge address    [https://gitlab.com]
  Name             [GitLab (partners)]
  Address          https://pullabel.acme.com/ [gitlab-partners]
  Sign-in app      Create an OAuth application at gitlab.com/-/user_settings/applications with:
                     Redirect URI   https://pullabel.acme.com/callback   [Copy]
                     Confidential   unchecked
                     Scopes         read_api
  Application ID   [                ]
  [ ] Let people sign in with a read-only personal access token
  Who can sign in  [acme/partners   ]
  Admins           [id:1234         ]
  [Add forge]   [Test connection]   [Cancel]
```

### The server admin

There's no account and no password. `pullabel-annotate admin`, run where the server runs, prints a link:

```
Open this in your browser. It works once, within 10 minutes, and signs you in for 8 hours:

  https://pullabel.acme.com/admin#8c1f0a52e6d94b7f3a60c2de915b4477
```

Whoever can run that command can already run `forge add`, so the link gives them nothing new. Every sign-in takes access to the server, which is fine for a page people open to add or change a forge.

- On your own machine, a server with no forge prints a link when it starts, so trying Pullabel is one command and one click. A server for a team logs the command instead, because more people may read its log than may add forges.
- The token is 16 random bytes. The database keeps its hash and when it expires, and opening the link turns that row into the session, in one statement. A link can't be used twice, and a copy of the database opens nothing.
- It comes after the `#`, which browsers don't send: it's in no access log, proxy log or `Referer`. The page takes it out of the address bar before using it.
- The session has a cookie of its own, `pullabel_admin`, `SameSite=Strict` and sent only to `/api/admin`.
- Sign out ends it. `sign-out --all` ends every admin session and unopened link, besides everyone's sessions on the forges.
- Without a session, `/admin` says how to get a link, with the command the way this server is run.
- The server admin manages forges and nothing else: they see no datasets or answers. A forge's own admins see and manage its datasets, and can't open `/admin`.

Only this session reaches the admin API. The server connects to a forge's address at sign-in, so whoever can set one can make the server call it.

### Configuration

Only the server's own settings are left: `PUBLIC_URL`, `DATABASE_URL`, `PULLABEL_DATA`, `LISTEN_ADDR`, `TLS_CERT_FILE`, `TLS_KEY_FILE`, `SESSION_TTL`, `LOG_FORMAT`, `MENU_LINKS`. The SQLite file is `pullabel.db`.

`init` asks for the public address and, with `--compose`, about Caddy. It ends with how to start Pullabel and get a link to the admin page. `check` reports on the settings, the database and every forge.

## Addresses

| Address | What it is |
| --- | --- |
| `/` | Choose a forge. With one, goes straight to it. With none, goes to `/admin` |
| `/<slug>/…` | That forge's app |
| `/<slug>/api/…` | That forge's API |
| `/admin`, `/api/admin/…` | The server admin |
| `/callback` | Where every forge's sign-in comes back |
| `/healthz`, `/readyz` | As now |

A forge's address always has its slug, also when it's the only one. Adding a second forge changes nothing for the people on the first.

A slug is 2 to 40 lowercase letters, digits and dashes, starting and ending with a letter or digit. `admin`, `api`, `assets`, `callback`, `healthz` and `readyz` are refused. The form suggests one from the name.

The server writes the base path into `index.html`, and the web app uses it for its routes and API calls. Each page is served with its own forge's Content Security Policy, so a page for one forge can't connect to another.

The marketing home page leaves the app. It's built only for the public website, and an install's `/` is for getting to work.

### Sign-in

- **One callback.** Every forge uses `<PUBLIC_URL>/callback`, so one sign-in app can serve several connections to the same address. `/callback` reads which forge the sign-in started from (kept in `sessionStorage` beside the PKCE state) and moves to `/<slug>/callback`, which has the right security policy for the token exchange. The `redirect_uri` sent to the forge stays `<PUBLIC_URL>/callback`.
- **A session per forge.** The cookie's path is `/<slug>`, so someone can be signed in to two at once. The session lookup includes the forge, so a cookie copied to another slug isn't signed in there.
- **Browser tokens are kept per forge**, by adding the forge's ID to the `sessionStorage` keys. One forge's token is never sent to another.

## Database

The eight migrations are replaced by one new schema, written for this design. Migrations keep working as they do for what comes after. The server refuses a database whose schema version is newer than it knows, which also covers one made by 0.6.

- Every table with data has a required `forge_id`, and it's part of every foreign key, so a label can't point at another forge's dataset. Deleting a forge deletes everything under it.
- **`labels` and `skips` become one table, `answers`.** A rater has one answer per MR, a label or a skip, and the primary key now guarantees it.
- Head commits and answer times are always required. They were optional only for rows from before they existed. Base commits stay optional: GitLab's search doesn't return them, and fetching every MR to get one would slow adding MRs down.
- Postgres and SQLite both stay. SQLite is what makes `npx pullabel-annotate` work with nothing else installed.

### Keeping forges apart

**First layer, the store.** Dataset and session methods live on a store scoped to one forge, `st.Forge(id)`, and every query in it filters by `forge_id`. The unscoped store has only forge management, admin sessions, migrations and the hourly purge.

**Second layer, Postgres.** Each table has row-level security, enabled and forced, comparing `forge_id` with a setting made with `set_config(…, true)`. That lasts for one transaction, so it's safe with connection poolers, and means every scoped call runs in a transaction. Migrations and the purge use a value that stands for all forges.

Superusers and roles with `BYPASSRLS` skip row-level security. The Compose setup creates an ordinary role for Pullabel instead of connecting as the superuser. For other databases, startup and `check` warn when the role skips it. SQLite has no second layer.

## Export

Two GitLab connections would both export `"forge": "gitlab"`, with the same project and user numbers meaning different things, so rows gain `forge_url`. `head_sha` and the time of an answer are never `null`; `base_sha` is when the forge's search didn't give one. `format` becomes 4, so a 0.6 file can't be mistaken for a new one, and the docs describe only 4.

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

- Also `Forges`, `UpdateForge`, `RemoveForge`, `TestForge`, `AdminLink` and `Close`. Everything else stays in `internal/`.
- The admin page and the forge list at `/` are options, off unless asked for. The standalone program turns both on. With them off, the host adds forges through the package and decides which addresses are allowed.
- It never reads the environment, and logs through a logger it's given.
- Until 1.0 the package may change between minor versions, with a line in the release notes.

The built web app isn't in the repository, so a Go import alone has none. Each release attaches it as `pullabel-annotate-web_<version>.tar.gz`, covered by the signed checksums.

## Menu links

`MENU_LINKS=Handbook=https://wiki.example.com/labeling,Status=/status` adds links to the top menu, after Datasets. An address is `https://…`, `http://…` or a path on this server. Programs that embed Pullabel give a function instead, and can return different links per forge.

## Also removed

Left over from earlier versions, with nobody to serve: the `/datasets/:id/add` redirect, the optional head commit in the add-MRs request and the code that handles MRs without one, and the docs on export formats 1 to 3.

## Testing

- **Isolation:** two forges with the same user IDs, project IDs and MR numbers. Every dataset endpoint, called from one with the other's dataset ID, answers 404. A new dataset route without this test fails the suite.
- **Row-level security:** on Postgres, as an ordinary role, a query without a filter returns only the current forge's rows, and nothing at all with no forge set.
- **Admin:** every admin route answers 401 to no session and to a forge admin's session, and 404 when the admin page is off. The admin session reads no datasets. A link works once, and not after 10 minutes.
- **Parity:** the page and the command accept and refuse the same forges, from one shared table of cases.
- **Sign-in:** the callback returns to the forge it started from, and tokens stay with their forge.
- **By hand:** a new install from `init` on, then two GitLab connections and one GitHub.

## Order of work

Each step leaves `main` working. 0.7.0 has the first one; the others follow in later releases.

1. The new schema, the scoped store, row-level security, slugs and sign-in per forge, and the `forge` commands. Forge settings leave the configuration and `init`. `/` lists the forges. Forges are managed by command only.
2. `/admin`, and the `admin` command that prints a link to it.
3. The `annotate` package, the web app in releases, menu links.

Docs, the Helm chart and the dev setup change with each step.
