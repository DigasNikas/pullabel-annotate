// Browser-side GitHub client (GitHub.com and GitHub Enterprise Server). Pull
// request data goes straight from GitHub to this page with the rater's own
// token; nothing here is sent to the Pullabel server. GitHub's words map to
// the shared ones: a repository is a project, a pull request an MR, and a
// group is an organization or organization/team.
import { getConfig } from "../config";
import { forgeToken, refreshForgeToken } from "../oauth";
import {
  ForgeError,
  unauthorized,
  type Commit,
  type Discussion,
  type FileDiff,
  type GroupRef,
  type MergedMR,
  type MRFilter,
  type Note,
  type ProjectRef,
  type UserRef,
} from "./types";

const PER_PAGE = 100;

async function apiBase(): Promise<string> {
  const cfg = await getConfig();
  return cfg.api_url ?? (new URL(cfg.forge_url).host === "github.com" ? "https://api.github.com" : `${cfg.forge_url}/api/v3`);
}

// GitHub App tokens expire after eight hours; an expired one is refreshed
// once, and the call tried again, before the user is sent back to sign in.
async function ghFetch(path: string, params?: Record<string, string>, accept = "application/vnd.github+json"): Promise<Response> {
  const qs = params ? `?${new URLSearchParams(params)}` : "";
  const url = `${await apiBase()}${path}${qs}`;
  const call = (token: string) =>
    fetch(url, { headers: { Authorization: `Bearer ${token}`, Accept: accept, "X-GitHub-Api-Version": "2022-11-28" } });
  const token = forgeToken();
  if (!token) unauthorized();
  let res = await call(token);
  if (res.status === 401 && (await refreshForgeToken())) res = await call(forgeToken()!);
  if (res.status === 401) unauthorized();
  if (!res.ok) throw new ForgeError(res.status);
  return res;
}

async function gh<T>(path: string, params?: Record<string, string>): Promise<T> {
  return (await ghFetch(path, params)).json() as Promise<T>;
}

// pages reads a list endpoint page by page until `more` says stop or a page
// comes back short.
async function pages<T>(
  path: string,
  params: Record<string, string>,
  more: (batch: T[]) => boolean = () => true,
  maxPages = Infinity,
): Promise<T[]> {
  const out: T[] = [];
  for (let page = 1; page <= maxPages; page++) {
    const batch = await gh<T[]>(path, { ...params, per_page: String(PER_PAGE), page: String(page) });
    out.push(...batch);
    if (batch.length < PER_PAGE || !more(batch)) return out;
  }
  return out;
}

// GitHub can't search these lists, so pickers read them whole and filter
// here. Past PICKER_PAGES pages (5,000 entries), type more of the name.
const PICKER_PAGES = 50;
const pickerList = <T>(path: string, params: Record<string, string> = {}) => pages<T>(path, params, () => true, PICKER_PAGES);

type RawRepo = { id: number; full_name: string; html_url: string; default_branch?: string };

// Datasets store repository IDs, which survive renames. Calls go by name, so
// each ID is looked up once.
const names = new Map<number, Promise<string>>();
function repoPath(id: number): Promise<string> {
  let p = names.get(id);
  if (!p) {
    p = gh<RawRepo>(`/repositories/${id}`).then((r) => `/repos/${r.full_name}`);
    p.catch(() => names.delete(id));
    names.set(id, p);
  }
  return p;
}

const toProject = (r: RawRepo): ProjectRef & { default_branch?: string } => ({
  id: r.id,
  path_with_namespace: r.full_name,
  web_url: r.html_url,
  default_branch: r.default_branch,
});

export async function getProject(idOrPath: number | string) {
  const path = typeof idOrPath === "number" || /^\d+$/.test(String(idOrPath)) ? `/repositories/${idOrPath}` : `/repos/${idOrPath}`;
  return toProject(await gh<RawRepo>(path));
}

// listMyProjects returns repositories the user can see through this app,
// most recently pushed first, filtered by name.
export async function listMyProjects(search: string): Promise<ProjectRef[]> {
  const repos = await pickerList<RawRepo>("/user/repos", { sort: "pushed" });
  const q = search.toLowerCase();
  return repos
    .filter((r) => r.full_name.toLowerCase().includes(q))
    .map(({ id, full_name, html_url }) => ({ id, path_with_namespace: full_name, web_url: html_url }));
}

type RawOrg = { id: number; login: string };
type RawTeam = { id: number; slug: string; html_url: string; organization: { login: string } };

// listMyGroups returns the user's organizations and teams, as org and
// org/team.
export async function listMyGroups(search: string): Promise<GroupRef[]> {
  const [orgs, teams] = await Promise.all([
    pickerList<RawOrg>("/user/orgs").catch(() => [] as RawOrg[]),
    pickerList<RawTeam>("/user/teams").catch(() => [] as RawTeam[]),
  ]);
  const q = search.toLowerCase();
  const { forge_url } = await getConfig();
  return [
    ...orgs.map((o) => ({ id: o.id, full_path: o.login, web_url: `${forge_url}/${o.login}` })),
    ...teams.map((t) => ({ id: t.id, full_path: `${t.organization.login}/${t.slug}`, web_url: t.html_url })),
  ].filter((g) => g.full_path.toLowerCase().includes(q));
}

// listMembers returns a repository's collaborators (by ID), or an
// organization's or team's members (by org or org/team). GitHub lists
// logins only, without names. Lists the user may not see come back empty.
export async function listMembers(source: { kind: "project" | "group"; ref: string }, query: string): Promise<UserRef[]> {
  let path: string;
  if (source.kind === "project") path = `${await repoPath(Number(source.ref))}/collaborators`;
  else {
    const [org, team] = source.ref.split("/");
    path = team ? `/orgs/${org}/teams/${team}/members` : `/orgs/${org}/members`;
  }
  let raw: { id: number; login: string }[];
  try {
    raw = await pickerList(path);
  } catch (e) {
    if (e instanceof ForgeError && (e.status === 403 || e.status === 404)) return [];
    throw e;
  }
  const q = query.toLowerCase();
  return raw.filter((u) => u.login.toLowerCase().includes(q)).map((u) => ({ id: u.id, username: u.login, name: "" }));
}

export async function getUser(id: number): Promise<{ id: number; username: string }> {
  const u = await gh<{ id: number; login: string }>(`/user/${id}`);
  return { id: u.id, username: u.login };
}

type RawPR = {
  number: number;
  title: string;
  body: string | null;
  user: { id: number; login: string };
  html_url: string;
  merged_at: string | null;
  updated_at: string;
  merge_commit_sha: string | null;
  head: { sha: string };
  base: { sha: string };
  changed_files?: number;
};

function toMergedMR(repoId: number, pr: RawPR): MergedMR {
  return {
    project_id: repoId,
    iid: pr.number,
    title: pr.title,
    author: { id: pr.user.id, username: pr.user.login },
    merged_at: pr.merged_at ?? "",
    web_url: pr.html_url,
    // For merge, squash and rebase merges alike, the commit the PR landed as.
    merge_sha: pr.merge_commit_sha ?? "",
    changes_count: pr.changed_files === undefined ? null : String(pr.changed_files),
    description: pr.body ?? "",
    head_sha: pr.head.sha,
    // The target branch as the pull request last saw it. The diff runs from
    // where head branched off it.
    base_sha: pr.base.sha,
  };
}

// listMergedMRs returns merged pull requests with merged_at in
// [mergedAfter, mergedBefore). GitHub can't list by merge date, and its
// search stops at 1,000 results, so this reads closed pull requests, most
// recently updated first, and stops once they were last updated before
// mergedAfter (a pull request is updated when it merges).
export async function listMergedMRs(repoId: number, f: MRFilter): Promise<MergedMR[]> {
  const after = f.mergedAfter ? new Date(f.mergedAfter).getTime() : -Infinity;
  const before = f.mergedBefore ? new Date(f.mergedBefore).getTime() : Infinity;
  const params: Record<string, string> = { state: "closed", sort: "updated", direction: "desc" };
  if (f.targetBranch) params.base = f.targetBranch;
  const all = await pages<RawPR>(`${await repoPath(repoId)}/pulls`, params, (batch) =>
    batch.every((pr) => new Date(pr.updated_at).getTime() >= after),
  );
  const seen = new Set<number>();
  const out: MergedMR[] = [];
  for (const pr of all) {
    if (!pr.merged_at || seen.has(pr.number)) continue;
    const t = new Date(pr.merged_at).getTime();
    if (t < after || t >= before) continue;
    seen.add(pr.number);
    out.push(toMergedMR(repoId, pr));
  }
  return out.sort((a, b) => a.iid - b.iid);
}

export async function getMR(repoId: number, number: number): Promise<MergedMR> {
  return toMergedMR(repoId, await gh<RawPR>(`${await repoPath(repoId)}/pulls/${number}`));
}

type RawFile = {
  filename: string;
  previous_filename?: string;
  status: "added" | "removed" | "modified" | "renamed" | "copied" | "changed" | "unchanged";
  additions: number;
  deletions: number;
  patch?: string;
};

// getMRDiffs returns each file's change. GitHub's patch is the same unified
// diff GitLab gives; it leaves it out for binary files and very large diffs.
export async function getMRDiffs(repoId: number, number: number): Promise<FileDiff[]> {
  const files = await pages<RawFile>(`${await repoPath(repoId)}/pulls/${number}/files`, {});
  return files.map((f) => ({
    old_path: f.previous_filename ?? f.filename,
    new_path: f.filename,
    diff: f.patch ? `${f.patch}\n` : "",
    new_file: f.status === "added",
    deleted_file: f.status === "removed",
    renamed_file: f.status === "renamed",
    too_large: !f.patch && f.additions + f.deletions > 0,
  }));
}

// getRawFile returns a file's text at a commit, for showing more context.
export async function getRawFile(repoId: number, path: string, ref: string): Promise<string> {
  const encoded = path.split("/").map(encodeURIComponent).join("/");
  return (await ghFetch(`${await repoPath(repoId)}/contents/${encoded}`, { ref }, "application/vnd.github.raw")).text();
}

type RawCommit = { sha: string; html_url: string; commit: { message: string; author: { name: string; date: string } } };

export async function getMRCommits(repoId: number, number: number): Promise<Commit[]> {
  // GitHub lists at most 250 commits of a pull request.
  const raw = await pages<RawCommit>(`${await repoPath(repoId)}/pulls/${number}/commits`, {});
  return raw.map((c) => ({
    id: c.sha,
    short_id: c.sha.slice(0, 7),
    title: c.commit.message.split("\n")[0],
    author_name: c.commit.author.name,
    created_at: c.commit.author.date,
    web_url: c.html_url,
  }));
}

type RawComment = {
  id: number;
  body: string;
  user: { login: string } | null;
  created_at: string;
  path?: string;
  line?: number | null;
  original_line?: number | null;
  side?: "LEFT" | "RIGHT";
  in_reply_to_id?: number;
};
type RawReview = { id: number; body: string | null; user: { login: string } | null; submitted_at: string | null; state: string };

const note = (c: { id: number; body: string; user: { login: string } | null; created_at: string }, position?: Note["position"]): Note => ({
  id: c.id,
  body: c.body,
  author: { username: c.user?.login ?? "ghost" },
  created_at: c.created_at,
  system: false,
  position: position ?? null,
});

// getMRDiscussions returns the pull request's comment threads: comments on
// lines of the diff (grouped into threads by reply), conversation comments,
// and review summaries that say something.
export async function getMRDiscussions(repoId: number, number: number): Promise<Discussion[]> {
  const repo = await repoPath(repoId);
  const [lineComments, comments, reviews] = await Promise.all([
    pages<RawComment>(`${repo}/pulls/${number}/comments`, {}),
    pages<RawComment>(`${repo}/issues/${number}/comments`, {}),
    pages<RawReview>(`${repo}/pulls/${number}/reviews`, {}),
  ]);
  const threads = new Map<number, Discussion>();
  for (const c of lineComments) {
    const root = c.in_reply_to_id ?? c.id;
    const line = c.line ?? c.original_line ?? null;
    const position = c.side === "LEFT" ? { old_path: c.path, old_line: line } : { new_path: c.path, new_line: line };
    const t = threads.get(root) ?? { id: `line-${root}`, notes: [] };
    t.notes.push(note(c, t.notes.length === 0 ? position : undefined));
    threads.set(root, t);
  }
  const all: Discussion[] = [
    ...threads.values(),
    ...comments.map((c) => ({ id: `comment-${c.id}`, notes: [note(c)] })),
    ...reviews
      .filter((r) => r.body && r.body.trim())
      .map((r) => ({ id: `review-${r.id}`, notes: [note({ id: r.id, body: r.body!, user: r.user, created_at: r.submitted_at ?? "" })] })),
  ];
  return all.sort((a, b) => a.notes[0].created_at.localeCompare(b.notes[0].created_at));
}
