// Browser-side GitHub client (GitHub.com and GitHub Enterprise Server). Pull
// request data goes straight from GitHub to this page with the rater's own
// token; nothing here is sent to the Pullabel server. GitHub's words map to
// the shared ones: a repository is a project, a pull request an MR, and a
// group is an organization or organization/team.
import { getConfig, type Config } from "../config";
import { forgeToken, refreshForgeToken } from "../oauth";
import { readPages, toPage, type OnProgress, type SearchOptions } from "./paging";
import {
  ForgeError,
  unauthorized,
  type Commit,
  type Discussion,
  type FileDiff,
  type GroupRef,
  type MergedMR,
  type MRFilter,
  type ProjectRef,
  type UserRef,
} from "./types";
import {
  mergedInRange,
  orEmpty,
  repoPaths,
  toCommit,
  toMergedMR,
  toNote,
  type RawComment,
  type RawCommit,
  type RawPR as Raw,
} from "./pulls";

const PER_PAGE = 100;

const apiBase = (cfg: Config) =>
  cfg.api_url ?? (new URL(cfg.forge_url).host === "github.com" ? "https://api.github.com" : `${cfg.forge_url}/api/v3`);

// GitHub App tokens expire after eight hours; an expired one is refreshed
// once, and the call tried again, before the user is sent back to sign in.
async function ghFetch(
  path: string,
  params?: Record<string, string>,
  accept = "application/vnd.github+json",
  signal?: AbortSignal,
): Promise<Response> {
  const cfg = await getConfig();
  const qs = params ? `?${new URLSearchParams(params)}` : "";
  const url = `${apiBase(cfg)}${path}${qs}`;
  const call = (token: string) =>
    fetch(url, { headers: { Authorization: `Bearer ${token}`, Accept: accept, "X-GitHub-Api-Version": "2022-11-28" }, signal });
  const token = forgeToken(cfg);
  if (!token) unauthorized();
  let res = await call(token);
  if (res.status === 401 && (await refreshForgeToken(cfg))) res = await call(forgeToken(cfg)!);
  if (res.status === 401) unauthorized();
  if (!res.ok) throw new ForgeError(res.status);
  return res;
}

async function gh<T>(path: string, params?: Record<string, string>): Promise<T> {
  return (await ghFetch(path, params)).json() as Promise<T>;
}

// pages reads a list to its end, or until `more` says the rest doesn't matter.
function pages<T>(
  path: string,
  params: Record<string, string> = {},
  o: { more?: (items: T[]) => boolean; maxPages?: number; onProgress?: OnProgress; signal?: AbortSignal } = {},
): Promise<T[]> {
  return readPages(
    async (page) =>
      toPage<T>(
        await ghFetch(path, { ...params, per_page: String(PER_PAGE), page: String(page) }, undefined, o.signal),
        (items) => items.length >= PER_PAGE,
      ),
    o,
  );
}

// GitHub can't search these lists, so pickers read them whole and filter
// here. Past PICKER_PAGES pages (5,000 entries), type more of the name.
const PICKER_PAGES = 50;
const pickerList = <T>(path: string, params: Record<string, string> = {}) => pages<T>(path, params, { maxPages: PICKER_PAGES });

type RawRepo = { id: number; full_name: string; html_url: string; default_branch?: string };

const repoPath = repoPaths((id) => gh<RawRepo>(`/repositories/${id}`));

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
export async function listMembers(
  source: { kind: "project" | "group"; ref: string },
  query: string,
  { everyone = false } = {},
): Promise<UserRef[]> {
  let path: string;
  if (source.kind === "project") path = `${await repoPath(Number(source.ref))}/collaborators`;
  else {
    const [org, team] = source.ref.split("/");
    path = team ? `/orgs/${org}/teams/${team}/members` : `/orgs/${org}/members`;
  }
  const raw = await orEmpty(pages<{ id: number; login: string }>(path, {}, { maxPages: everyone ? undefined : PICKER_PAGES }));
  const q = query.toLowerCase();
  return raw.filter((u) => u.login.toLowerCase().includes(q)).map((u) => ({ id: u.id, username: u.login, name: "" }));
}

// searchUsers finds people on GitHub by login, for adding raters the
// repository doesn't list: GitHub lists collaborators only to those who can
// write, which a read-only app can't. Organizations are left out: as a person,
// one could never sign in.
export async function searchUsers(query: string): Promise<UserRef[]> {
  const q = query.trim();
  if (!q) return [];
  const res = await gh<{ items: { id: number; login: string }[] }>("/search/users", { q: `${q} in:login type:user`, per_page: "10" });
  return res.items.map((u) => ({ id: u.id, username: u.login, name: "" }));
}

export async function getUser(id: number): Promise<UserRef> {
  const u = await gh<{ id: number; login: string; name: string | null }>(`/user/${id}`);
  return { id: u.id, username: u.login, name: u.name ?? "" };
}

// updated_at says when the pull request last changed; listing stops there.
type RawPR = Raw & { updated_at: string };

// GitHub's base is the target branch as the pull request last saw it; the
// diff runs from where head branched off it.
const base = (pr: Raw) => pr.base.sha;

// listMergedMRs returns merged pull requests with merged_at in
// [mergedAfter, mergedBefore). GitHub can't list by merge date, and its
// search stops at 1,000 results, so this reads closed pull requests, most
// recently updated first, and stops once they were last updated before
// mergedAfter (a pull request is updated when it merges).
export async function listMergedMRs(repoId: number, f: MRFilter, o: SearchOptions = {}): Promise<MergedMR[]> {
  const after = f.mergedAfter ? new Date(f.mergedAfter).getTime() : -Infinity;
  const params: Record<string, string> = { state: "closed", sort: "updated", direction: "desc" };
  if (f.targetBranch) params.base = f.targetBranch;
  const more = (batch: RawPR[]) => batch.every((pr) => new Date(pr.updated_at).getTime() >= after);
  const all = await pages<RawPR>(`${await repoPath(repoId)}/pulls`, params, { ...o, more });
  return mergedInRange(repoId, all, f, base);
}

export async function getMR(repoId: number, number: number): Promise<MergedMR> {
  const pr = await gh<Raw>(`${await repoPath(repoId)}/pulls/${number}`);
  return toMergedMR(repoId, pr, base(pr));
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

export async function getMRCommits(repoId: number, number: number): Promise<Commit[]> {
  // GitHub lists at most 250 commits of a pull request.
  const raw = await pages<RawCommit>(`${await repoPath(repoId)}/pulls/${number}/commits`, {});
  return raw.map(toCommit);
}

type RawLineComment = RawComment & {
  path?: string;
  line?: number | null;
  original_line?: number | null;
  side?: "LEFT" | "RIGHT";
  in_reply_to_id?: number;
};
type RawReview = { id: number; body: string | null; user: { login: string } | null; submitted_at: string | null; state: string };

// getMRDiscussions returns the pull request's comment threads: comments on
// lines of the diff (grouped into threads by reply), conversation comments,
// and review summaries that say something.
export async function getMRDiscussions(repoId: number, number: number): Promise<Discussion[]> {
  const repo = await repoPath(repoId);
  const [lineComments, comments, reviews] = await Promise.all([
    pages<RawLineComment>(`${repo}/pulls/${number}/comments`, {}),
    pages<RawComment>(`${repo}/issues/${number}/comments`, {}),
    pages<RawReview>(`${repo}/pulls/${number}/reviews`, {}),
  ]);
  const threads = new Map<number, Discussion>();
  for (const c of lineComments) {
    const root = c.in_reply_to_id ?? c.id;
    const line = c.line ?? c.original_line ?? null;
    const position = c.side === "LEFT" ? { old_path: c.path, old_line: line } : { new_path: c.path, new_line: line };
    const t = threads.get(root) ?? { id: `line-${root}`, notes: [] };
    t.notes.push(toNote(c, t.notes.length === 0 ? position : undefined));
    threads.set(root, t);
  }
  const all: Discussion[] = [
    ...threads.values(),
    ...comments.map((c) => ({ id: `comment-${c.id}`, notes: [toNote(c)] })),
    ...reviews
      .filter((r) => r.body && r.body.trim())
      .map((r) => ({ id: `review-${r.id}`, notes: [toNote({ id: r.id, body: r.body!, user: r.user, created_at: r.submitted_at ?? "" })] })),
  ];
  return all.sort((a, b) => a.notes[0].created_at.localeCompare(b.notes[0].created_at));
}
