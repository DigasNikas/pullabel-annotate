# How it works

In these docs, MR means a GitLab merge request or a pull request, and project means a GitLab project or a repository. The app itself uses the words of the forge you're on.

## The flow

1. An owner creates a **dataset**: the source projects, the label keys, and the raters (forge groups, organizations, teams or individual people).
2. The owner adds merged MRs, in as many rounds as they like. Each round searches the projects by target branch and merge date (days in UTC, the last one included), narrows what it found if the owner wants (title words in or out, by number, authors left out, with a description, with comments, by files changed), then adds all of it, a random sample, or MRs picked by hand.
3. Each rater works through a queue and labels every MR once. The labeling page shows the MR as the forge has it (description, diff, commits, comment threads), read in the rater's browser with their own access.
4. Labeling is **blind**: raters never see each other's labels. They can change their own at any time, or skip an MR.
5. The owner **exports** the raw labels, one row per rater per MR.

On the labeling page, `d` switches between description and changes, `n` and `p` move between files, `o` opens the MR on the forge and `u` undoes the last answer. **Your labels** lists a rater's own answers, to change one, label something skipped, or send an MR back to the queue.

Label keys are free-form (`low`/`medium`/`high`, `1` to `4`, `feature`/`bugfix`). Pullabel doesn't interpret them, compute consensus or write anything back to the forge. A key that's been used can't be renamed, only retired, which hides it from raters and keeps it in the data.

## Roles

| Role | Can |
| --- | --- |
| Server admin (whoever can run Pullabel's commands) | Add, change and remove forges. Sees no datasets or answers |
| Admin of a forge (one of its Admins) | See and manage every dataset on that forge, and nothing of the forge's own settings |
| Dataset owner | Edit the dataset, add MRs, see progress and history, export, delete. Labels only if also a rater |
| Rater | Label every MR in the datasets they're on, and see only their own labels |

Anyone who can sign in can create a dataset, from the projects they can read. An owner or admin who is also a rater on a dataset can export it only once they've labeled or skipped every MR in it, since the export shows everyone's labels. MRs added later lock the export again until those are done too. Authors label their own MRs like everyone else.

Pullabel doesn't define teams. It uses the forge's groups, or organizations and teams (written `org` and `org/team`), read at sign-in. On GitLab, members of a group also count for its subgroups.

By default raters see the whole MR while labeling: title, author and merge date, description, changes, commits, discussions and links to the forge. Under **Advanced** on the dataset form the owner can hide any of these, to keep raters on what's being scored: only titles, say, or the diff without the discussion. At least one part stays. This shapes Pullabel's page only: raters can still open the MR on the forge with their own account. The export doesn't record it; changes to it show in the dataset's history.

The owner or an admin can delete a dataset from its edit page, after typing its name. That removes its MRs, answers and history for good, so export first; the server log records who deleted it.

The owner and admins also see **progress** (who's finished, which MRs have no labels yet or were often skipped, counts only, never answers) and a dataset's **history** (who changed what, and which searches added MRs: projects, merge dates and sampling, but not branch names, which Pullabel never stores).

## What's stored

| Stored | Never stored |
| --- | --- |
| Dataset settings, label keys, raters | Code, diffs, file contents |
| Project ID, MR number, merge, head and base commit SHAs | MR titles, descriptions, comments |
| Each rater's forge user ID, label or skip, and when | Forge tokens |
| How each MR entered the dataset, and the dataset's history | |

Each MR is stored with the commits it was added at: the commit it merged as, its head commit (whose diff raters read) and the base that diff was taken against. Before anyone labels, the labeling page checks that the forge still reports the same merge and head commits. If either changed, it says so and offers only Skip, so a label always refers to the commits in its export row. Comments posted after the merge stay hidden unless the rater asks for them, since they can give away how the change turned out.

## Security model

- **MR content never reaches the server.** The rater's browser fetches it from the forge with the rater's own token, and shows it there. It isn't uploaded to Pullabel or stored anywhere. The Content Security Policy only allows connections to Pullabel and to the forge the page is for. Descriptions and comments can have HTML in them: the page shows only the elements GitHub would, so nothing in them can run or restyle it. Pictures are links, since loading one from elsewhere would tell that site someone is reading the MR.
- **Tokens pass through the server at sign-in, and stay in the browser after.** At sign-in the browser hands the forge token to the server once, which uses it to learn who the person is and which groups they're in, then drops it and issues its own session cookie. It never stores or logs the token, and a test checks the database and logs for it. On GitHub the server also relays the device flow and token refresh, since GitHub's endpoints can't be called from a page; those tokens go straight back to the browser. So run Pullabel somewhere you'd trust with your raters' read-only tokens: whoever controls the server also controls the page that holds them. On GitLab it calls `/api/v4/personal_access_tokens/self`, `/oauth/token/info` (when the token isn't a personal one), `/api/v4/user` and `/api/v4/groups`; on GitHub, Gitea and Forgejo, `/user`, `/user/orgs` and `/user/teams`.
- **Access is read-only.** GitLab apps ask for `read_api`, the GitHub App for read access to contents, pull requests and members, Gitea apps for `read:repository`, `read:organization` and `read:user`. The forge enforces these. Pasted personal tokens are another matter: GitLab's scopes are checked, but GitHub fine-grained tokens and Gitea and Forgejo tokens can't be inspected, so they're as read-only as the person made them. See [Set up your forge](forges.md#personal-access-tokens).
- **Group changes take effect at the next sign-in.** Groups are read when someone signs in. Sign people out with `pullabel-annotate sign-out` to apply a removal at once: see [Sessions and access](operations.md#sessions-and-access).
- **Whoever runs the server manages its forges, and sees none of their data there.** The admin page opens with a link that only a command on the server can make. Someone who can run that command could add a forge with another one anyway, so the page gives nobody more than they had. It has no password, and its sign-in reaches no datasets or answers. A forge's admins can't open it. That separation is of the page alone: whoever has the server also has its database, labels included.
- **Forge permissions apply as they are.** A rater can only load MRs from projects they can already read, so Pullabel can't show anyone code they couldn't see before.
- **You run it**, on your infrastructure, with your database.

## Several forges

One Pullabel can connect to several forges: your own GitLab and GitLab.com, GitLab and GitHub side by side, or the same GitLab twice, for two departments. Each has its own address (`/acme/…`), datasets, answers, admins and sessions, and nothing crosses from one to another: see [how they're kept apart](operations.md#how-forges-are-kept-apart).

People choose a forge at `/` and sign in to it. With only one, `/` leads straight there. They can be signed in to two at once, but an account on GitLab and one on GitHub are two users to Pullabel, and a dataset's projects are all on one forge.

Whoever runs Pullabel adds the forges, on the admin page or with commands: see [Set up your forges](forges.md). That's not something a forge's admins can do.
