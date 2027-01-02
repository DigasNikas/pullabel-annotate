# Set up your forges

A forge, in Pullabel, is a connection to a GitLab, GitHub, Gitea or Forgejo: where it is, how people sign in, who may, and who its admins are. One Pullabel can have several. Each has its own address, such as `https://pullabel.example.com/acme`, with its own datasets, answers, admins and sessions. Two can connect to the same GitLab with different groups, and still share nothing.

Whoever runs Pullabel adds them, on the admin page or with commands. Both follow the same rules and change the same forges.

## On the admin page

This prints a link to it ([how to run it](install.md#commands) depends on how Pullabel is installed):

```sh
pullabel-annotate admin
```

Open the link within 10 minutes, then press **+ Add forge**. The form says what to create on the forge so that people can sign in, with your own addresses filled in. **Test connection** says whether the forge answers and knows that app. Once it's added, the forge's address is in the list. With several replicas, as the Helm chart runs by default, give the others 10 seconds: until then that address can say there's no page.

**Edit**, beside each forge, is where you change it, sign everyone out of it, or remove it. [Sessions and access](operations.md#the-admin-page) says how the link works and who can make one.

## With commands

For scripts and [agents](agents.md), or if you'd rather stay in the terminal. `forge app` says what to create on the forge, so that people can sign in:

```sh
pullabel-annotate forge app --kind gitlab --url https://gitlab.example.com
```

`forge add` connects it, with the client ID of what you created, and `forge test` says whether it answers and knows the app:

```sh
pullabel-annotate forge add acme --name "Acme GitLab" --kind gitlab --url https://gitlab.example.com \
  --client-id <application id> --allowed-groups acme/engineering --admins id:1234
pullabel-annotate forge test acme
```

A running Pullabel has the new forge within 10 seconds. With one, `/` leads straight to it. With more, people choose there.

## A forge's settings

| On the page | Option | Meaning |
| --- | --- | --- |
| Address | `<slug>` | The first part of the forge's address: `acme` is at `/acme`. 2 to 40 lowercase letters, digits and dashes. |
| Name | `--name` | What people see at the top of each page, and where they choose a forge. |
| Type | `--kind` | `gitlab`, `github`, `gitea` or `forgejo`. |
| Forge address | `--url` | Where the forge is, without a trailing path: `https://gitlab.com`, `https://gitlab.example.com`, `https://gitea.com`, `https://codeberg.org`. On GitHub, leave it out for GitHub.com or give your Enterprise Server, e.g. `https://github.acme.com`. |
| Application ID, or Client ID | `--client-id` | The client ID of the sign-in app: the GitLab or Gitea OAuth application, or the GitHub App. Not with Forgejo. |
| Let people sign in with a read-only personal access token | `--token-login` | Lets people sign in by pasting a read-only personal access token. Required with Forgejo. |
| Who can sign in | `--allowed-groups` | Who may sign in: a comma-separated list, or `*` for anyone with an account on the forge (quote it in a shell: `"*"`). On GitLab, group paths (`acme/engineering`); members of subgroups count. On GitHub, Gitea and Forgejo, organizations (`acme`) or teams (`acme/backend`). |
| Admins | `--admins` | Comma-separated people who can see and manage every dataset on this forge: `id:` and a forge user ID (`id:1234`), or a username. Prefer IDs: a username can be renamed or deleted and then taken by someone else. An admin who signs in by username gets a log line with their ID. |

You need at least one way to sign in: an app, personal access tokens, or both, in which case the sign-in page offers both. None of this is secret: no forge here needs a client secret.

## Changing or removing one

On the admin page, press **Edit** beside the forge. With commands, `forge list` shows the forges and their settings, and `forge edit <slug>` changes what you give it and leaves the rest:

```sh
pullabel-annotate forge edit acme --allowed-groups acme/engineering,acme/data
```

- People who are signed in keep the access they have until they sign in again. When you take a group or an admin away, end their sessions too: **Sign everyone out** on the page, or `pullabel-annotate sign-out --forge acme --all`. See [Sessions and access](operations.md#sessions-and-access).
- A new slug (Address on the page, `--slug`) is a new address: old links stop working and everyone on that forge signs in again. Both ways say so first.
- The kind and the forge's own address can't change, because the datasets hold that forge's project and MR numbers. Add another forge instead.

**Remove forge…** on the page, or `forge remove <slug>`, deletes a forge with its datasets, answers and sessions, for good. Both say how many there are and ask you to type the slug first. Export the datasets before, if you want to keep the labels.

## The sign-in app

Each forge needs one of these, made once by whoever runs Pullabel:

| Forge | Sign-in | You create |
| --- | --- | --- |
| GitLab | OAuth, in the browser | A non-confidential OAuth application |
| GitHub | Device code | A GitHub App |
| Gitea | OAuth, in the browser | A non-confidential OAuth2 application |
| Forgejo, Codeberg | Personal access token | Nothing |

The form on the admin page says where to create it and what to enter, with your own addresses filled in, and so does `forge app --kind <kind> --url <address>`. The details are below. `<PUBLIC_URL>` is where people open Pullabel, e.g. `https://pullabel.example.com`, or `http://localhost:8080` on your own machine. Whichever forge they're for, sign-ins come back to the same `<PUBLIC_URL>/callback`, so one app can serve several connections to the same forge.

Every kind can also use [personal access tokens](#personal-access-tokens) (`--token-login`), which is the quickest way to try Pullabel before creating an app.

### GitLab

Create an OAuth application for a user, a group, or the whole instance (Admin → Applications on self-managed GitLab):

- Redirect URI: `<PUBLIC_URL>/callback`
- Confidential: **unchecked**. Sign-in uses PKCE in the browser.
- Scopes: `read_api` only

Then add the forge with `--kind gitlab`, its `--url`, and the application ID as `--client-id`.

GitLab shows a consent screen at every sign-in for non-confidential apps, including after the two-hour token expires. On self-managed GitLab, an instance-level application marked **Trusted** skips it; GitLab.com doesn't offer that.

`read_api` is the narrowest scope that can read merge requests. It's read-only, but it covers everything the user can read through the API, not only MRs.

### GitHub

Create a GitHub App (Settings → Developer settings → GitHub Apps, on your organization or your account):

- **Enable Device Flow**: ticked
- Expire user authorization tokens: on. Request user authorization (OAuth) during installation: off.
- Callback URL: not used; if GitHub asks, give `<PUBLIC_URL>/callback`
- Webhook: off (untick Active)
- Repository permissions: **Contents** and **Pull requests**, read-only (Metadata read-only comes with them)
- Organization permissions: **Members**, read-only, so teams can be raters

Install the app on the organizations or repositories you want to label. Then add the forge with `--kind github`, the app's client ID as `--client-id`, and `--url` only for GitHub Enterprise Server.

A GitHub App sees private repositories, organizations and teams only where it's installed. If a private repository is missing from the dataset form, or the allowed groups don't match someone's organization, check the installation first.

GitHub's sign-in endpoints can't be called from a browser, so the server relays the device-flow calls without keeping or logging the answers. A GitHub OAuth App won't do: it can't read private repositories without the `repo` scope, which can also write.

### Gitea

Create an OAuth2 application (Settings → Applications for your account or an organization, or Site Administration → Applications):

- Redirect URI: `<PUBLIC_URL>/callback`
- Confidential client: **unchecked**

Then add the forge with `--kind gitea`, its `--url` (e.g. `https://gitea.com`), and the client ID as `--client-id`.

Pullabel asks for `read:repository`, `read:organization` and `read:user`, which needs Gitea 1.23 or later. Tokens last an hour and the browser renews them.

A self-hosted Gitea needs CORS on, since the browser calls it directly. In `app.ini`:

```ini
[cors]
ENABLED = true
```

gitea.com has it on.

### Forgejo and Codeberg

Forgejo can't limit what an OAuth token may do, so Pullabel takes only personal access tokens there. There's no app to create: add the forge with `--token-login` and no `--client-id`.

```sh
pullabel-annotate forge add codeberg --name Codeberg --kind forgejo --url https://codeberg.org \
  --token-login --allowed-groups acme
```

Each person creates a token under Settings → Applications with read access to repository, organization and user, and pastes it on Pullabel's sign-in page. A self-hosted Forgejo needs CORS on, as Gitea does; Codeberg has it on.

## Personal access tokens

With `--token-login`, the sign-in page also takes a pasted token. The server checks what it can:

| Forge | Accepted |
| --- | --- |
| GitLab | Tokens with `read_api` (and optionally `read_user`). Anything broader is refused. |
| GitHub | Fine-grained tokens (`github_pat_…`). Classic tokens (`ghp_…`, or 40 hex characters if made before 2021) are refused, since they can't read private repositories without write access. |
| Gitea, Forgejo | Personal tokens of any kind. |

Only GitLab lets Pullabel check a token's scopes. GitHub has no API that lists a fine-grained token's permissions, and Gitea and Forgejo can't describe a token's scopes, so on those forges Pullabel accepts the token as it is. A token created with write access keeps it: Pullabel itself only ever reads (its pages make `GET` requests to the forge and nothing else), but the token in the person's browser could do more. Tell people which permissions to tick:

| Forge | Create the token with |
| --- | --- |
| GitLab | `read_api` |
| GitHub | Fine-grained, for the repositories to label: Contents and Pull requests read-only; Members read-only on the organization if teams are raters |
| Gitea, Forgejo | Read on repository, organization and user, nothing else |

Personal tokens can also live up to a year, against hours for OAuth tokens. For a team, prefer the forge app (GitLab, GitHub, Gitea): its permissions are fixed by the admin who registers it and enforced by the forge, whatever each person does. On Forgejo, which has no read-only OAuth, personal tokens are the only option, so write the permissions above into your onboarding.
