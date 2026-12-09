# Set up your forge

People sign in to Pullabel with their forge account. Each forge needs one of these, made once by whoever runs Pullabel:

| Forge | Sign-in | You create |
| --- | --- | --- |
| GitLab | OAuth, in the browser | A non-confidential OAuth application |
| GitHub | Device code | A GitHub App |
| Gitea | OAuth, in the browser | A non-confidential OAuth2 application |
| Forgejo, Codeberg | Personal access token | Nothing |

None of them has a client secret: Pullabel only needs the client ID. Every forge can also use personal access tokens (`ALLOW_TOKEN_LOGIN=true`), which is the quickest way to try Pullabel before creating an app.

In the examples, `<PUBLIC_URL>` is where people open Pullabel, e.g. `https://pullabel.example.com`, or `http://localhost:8080` on your own machine.

## GitLab

Create an OAuth application for a user, a group, or the whole instance (Admin → Applications on self-managed GitLab):

- Redirect URI: `<PUBLIC_URL>/callback`
- Confidential: **unchecked**. Sign-in uses PKCE in the browser.
- Scopes: `read_api` only

Then set `FORGE=gitlab`, `FORGE_URL` and `FORGE_CLIENT_ID` to the application ID.

GitLab shows a consent screen at every sign-in for non-confidential apps, including after the two-hour token expires. On self-managed GitLab, an instance-level application marked **Trusted** skips it; GitLab.com doesn't offer that.

`read_api` is the narrowest scope that can read merge requests. It's read-only, but it covers everything the user can read through the API, not only MRs.

## GitHub

Create a GitHub App (Settings → Developer settings → GitHub Apps, on your organization or your account):

- **Enable Device Flow**: ticked
- Expire user authorization tokens: on. Request user authorization (OAuth) during installation: off.
- Callback URL: not used; if GitHub asks, give `<PUBLIC_URL>/callback`
- Webhook: off (untick Active)
- Repository permissions: **Contents** and **Pull requests**, read-only (Metadata read-only comes with them)
- Organization permissions: **Members**, read-only, so teams can be raters

Install the app on the organizations or repositories you want to label. Then set `FORGE=github`, `FORGE_CLIENT_ID` to the app's client ID, and `FORGE_URL` only for GitHub Enterprise Server.

A GitHub App sees private repositories, organizations and teams only where it's installed. If a private repository is missing from the dataset form, or `ALLOWED_GROUPS` doesn't match someone's organization, check the installation first.

GitHub's sign-in endpoints can't be called from a browser, so the server relays the device-flow calls without keeping or logging the answers. A GitHub OAuth App won't do: it can't read private repositories without the `repo` scope, which can also write.

## Gitea

Create an OAuth2 application (Settings → Applications for your account or an organization, or Site Administration → Applications):

- Redirect URI: `<PUBLIC_URL>/callback`
- Confidential client: **unchecked**

Then set `FORGE=gitea`, `FORGE_URL` (e.g. `https://gitea.com`) and `FORGE_CLIENT_ID`.

Pullabel asks for `read:repository`, `read:organization` and `read:user`, which needs Gitea 1.23 or later. Tokens last an hour and the browser renews them.

A self-hosted Gitea needs CORS on, since the browser calls it directly. In `app.ini`:

```ini
[cors]
ENABLED = true
```

gitea.com has it on.

## Forgejo and Codeberg

Forgejo can't limit what an OAuth token may do, so Pullabel takes only personal access tokens there. Set:

```sh
FORGE=forgejo
FORGE_URL=https://codeberg.org
ALLOW_TOKEN_LOGIN=true
```

and leave `FORGE_CLIENT_ID` unset. Each person creates a token under Settings → Applications with read access to repository, organization and user, and pastes it on Pullabel's sign-in page. A self-hosted Forgejo needs CORS on, as Gitea does; Codeberg has it on.

## Personal access tokens

With `ALLOW_TOKEN_LOGIN=true`, the sign-in page also takes a pasted token. The server checks what it can:

| Forge | Accepted |
| --- | --- |
| GitLab | Tokens with `read_api` (and optionally `read_user`). Anything broader is refused. |
| GitHub | Fine-grained tokens (`github_pat_…`), trusted to be read-only. Classic tokens (`ghp_…`) are refused, since they can't read private repositories without write access. |
| Gitea, Forgejo | Personal tokens, trusted to be read-only: neither forge can describe a token's scopes. |

Personal tokens can live up to a year, against hours for OAuth tokens, so prefer the app for a team.
