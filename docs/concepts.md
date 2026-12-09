# How it works

In these docs, MR means a GitLab merge request or a pull request, and project means a GitLab project or a repository. The app itself uses the words of the forge it runs against.

## The flow

1. An owner creates a **dataset**: the source projects, the label keys, and the raters (forge groups, organizations, teams or individual people).
2. The owner adds merged MRs, in as many rounds as they like. Each round searches the projects by merge date and target branch, then adds every match, a random sample, or MRs picked by hand.
3. Each rater works through a queue and labels every MR once. The labeling page shows the MR as the forge has it (description, diff, commits, comment threads), read in the rater's browser with their own access.
4. Labeling is **blind**: raters never see each other's labels. They can change their own at any time, or skip an MR.
5. The owner **exports** the raw labels, one row per rater per MR.

On the labeling page, `d` switches between description and changes, `n` and `p` move between files, `o` opens the MR on the forge and `u` undoes the last answer. **Your labels** lists a rater's own answers, to change one, label something skipped, or send an MR back to the queue.

Label keys are free-form (`low`/`medium`/`high`, `1` to `4`, `feature`/`bugfix`). Pullabel doesn't interpret them, compute consensus or write anything back to the forge. A key that's been used can't be renamed, only retired, which hides it from raters and keeps it in the data.

## Roles

| Role | Can |
| --- | --- |
| Admin (`ADMINS`) | See and manage every dataset |
| Dataset owner | Edit the dataset, add MRs, see progress and history, export, delete. Labels only if also a rater |
| Rater | Label every MR in the datasets they're on, and see only their own labels |

Anyone who can sign in can create a dataset, from the projects they can read. An owner who also rates their own dataset can export, and so see others' labels; if that matters, have someone else own it. Authors label their own MRs like everyone else.

Pullabel doesn't define teams. It uses the forge's groups, or organizations and teams (written `org` and `org/team`), read at sign-in. On GitLab, members of a group also count for its subgroups.

The owner or an admin can delete a dataset from its edit page, after typing its name. That removes its MRs, answers and history for good, so export first; the server log records who deleted it.

The owner and admins also see **progress** (who's finished, which MRs have no labels yet or were often skipped, counts only, never answers) and a dataset's **history** (who changed what, and which searches added MRs).

## What's stored

| Stored | Never stored |
| --- | --- |
| Dataset settings, label keys, raters | Code, diffs, file contents |
| Project ID, MR number, merge commit SHA | MR titles, descriptions, comments |
| Each rater's forge user ID, label or skip, and when | Forge tokens |
| How each MR entered the dataset, and the dataset's history | |

Each MR is stored with the commit it merged as. If the forge later reports another commit for it, the labeling page warns the rater; the label always refers to the stored commit.

## Security model

- **MR content never reaches the server.** The rater's browser fetches it from the forge with the rater's own token. The Content Security Policy only allows connections to the forge and to Pullabel.
- **Tokens stay in the browser.** At sign-in the server uses the token once to learn who the person is and which groups they're in, then drops it and issues its own session cookie. On GitLab it calls `/api/v4/personal_access_tokens/self`, `/api/v4/user` and `/api/v4/groups`; on GitHub, Gitea and Forgejo, `/user`, `/user/orgs` and `/user/teams`.
- **Access is read-only.** GitLab apps ask for `read_api`, the GitHub App for read access to contents, pull requests and members, Gitea apps for `read:repository`, `read:organization` and `read:user`. Pasted tokens are checked as far as each forge allows: see [Set up your forge](forges.md#personal-access-tokens).
- **Forge permissions apply as they are.** A rater can only load MRs from projects they can already read, so Pullabel can't show anyone code they couldn't see before.
- **You run it**, on your infrastructure, with your database.

## One instance, one forge

An instance serves one organization on one forge. To keep two departments apart, or to use two forges, run two instances, each with its own database: see [One database per forge](operations.md#one-database-per-forge).
