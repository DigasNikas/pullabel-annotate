// Browser-side Gitea and Forgejo client. Forgejo is a fork of Gitea and kept
// its API; where they differ, the configured forge decides. Pull request data
// goes straight from the forge to this page with the rater's own token;
// nothing here is sent to the Pullabel server. As on GitHub, a repository is
// a project, a pull request an MR, and a group is an organization or
// organization/team.
import { getConfig, type Config } from "../config";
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

// Servers cap pages at their MAX_RESPONSE_ITEMS (50 by default), so only an
// empty page ends a list.
const PER_PAGE = 50;
const MAX_PAGES = 100;

const apiBase = (cfg: Config) => cfg.api_url ?? `${cfg.forge_url}/api/v1`;

// An expired OAuth token is refreshed once, and the call tried again, before
// the user is sent back to sign in.
async function gtFetch(path: string, params?: Record<string, string>): Promise<Response> {
  const cfg = await getConfig();
  const qs = params ? `?${new URLSearchParams(params)}` : "";
  const url = `${apiBase(cfg)}${path}${qs}`;
  const call = (token: string) => fetch(url, { headers: { Authorization: `token ${token}` } });
  const token = forgeToken();
  if (!token) unauthorized();
  let res = await call(token);
  if (res.status === 401 && (await refreshForgeToken(cfg))) res = await call(forgeToken()!);
  if (res.status === 401) unauthorized();
  if (!res.ok) throw new ForgeError(res.status);
  return res;
}

async function gt<T>(path: string, params?: Record<string, string>): Promise<T> {
  return (await gtFetch(path, params)).json() as Promise<T>;
}

// pages reads a list endpoint page by page until a page comes back empty or
// `more` says stop.
async function pages<T>(path: string, params: Record<string, string>, more: (batch: T[]) => boolean = () => true): Promise<T[]> {
  const out: T[] = [];
  for (let page = 1; page <= MAX_PAGES; page++) {
    const batch = await gt<T[]>(path, { ...params, limit: String(PER_PAGE), page: String(page) });
    out.push(...batch);
    if (batch.length === 0 || !more(batch)) break;
  }
  return out;
}

// A list the user may not see comes back empty.
async function orEmpty<T>(p: Promise<T[]>): Promise<T[]> {
  try {
    return await p;
  } catch (e) {
    if (e instanceof ForgeError && (e.status === 403 || e.status === 404)) return [];
    throw e;
  }
}

type RawRepo = { id: number; full_name: string; html_url: string; default_branch?: string };

// Datasets store repository IDs, which survive renames. Calls go by name, so
// each ID is looked up once.
const names = new Map<number, Promise<string>>();
function repoPath(id: number): Promise<string> {
  let p = names.get(id);
  if (!p) {
    p = gt<RawRepo>(`/repositories/${id}`).then((r) => `/repos/${r.full_name}`);
    p.catch(() => names.delete(id));
    names.set(id, p);
  }
  return p;
}

export async function getProject(idOrPath: number | string) {
  const path = typeof idOrPath === "number" || /^\d+$/.test(String(idOrPath)) ? `/repositories/${idOrPath}` : `/repos/${idOrPath}`;
  const r = await gt<RawRepo>(path);
  return { id: r.id, path_with_namespace: r.full_name, web_url: r.html_url, default_branch: r.default_branch };
}

// listMyProjects returns repositories the user owns or works on, most
// recently updated first, found by name.
export async function listMyProjects(search: string): Promise<ProjectRef[]> {
  const me = await gt<{ id: number }>("/user");
  const res = await gt<{ data: RawRepo[] }>("/repos/search", {
    q: search,
    uid: String(me.id),
    sort: "updated",
    order: "desc",
    limit: String(PER_PAGE),
  });
  return res.data.map(({ id, full_name, html_url }) => ({ id, path_with_namespace: full_name, web_url: html_url }));
}

type RawOrg = { id: number; name: string; username?: string };
const orgName = (o: RawOrg) => o.username || o.name;
type RawTeam = { id: number; name: string; organization: RawOrg };

// listMyGroups returns the user's organizations and teams, as org and
// org/team.
export async function listMyGroups(search: string): Promise<GroupRef[]> {
  const [orgs, teams] = await Promise.all([orEmpty(pages<RawOrg>("/user/orgs", {})), orEmpty(pages<RawTeam>("/user/teams", {}))]);
  const { forge_url } = await getConfig();
  const q = search.toLowerCase();
  return [
    ...orgs.map((o) => ({ id: o.id, full_path: orgName(o), web_url: `${forge_url}/${orgName(o)}` })),
    ...teams.map((t) => ({
      id: t.id,
      full_path: `${orgName(t.organization)}/${t.name}`,
      web_url: `${forge_url}/org/${orgName(t.organization)}/teams/${t.name}`,
    })),
  ].filter((g) => g.full_path.toLowerCase().includes(q));
}

type RawUser = { id: number; login: string; full_name?: string };

// listMembers returns a repository's collaborators (by ID), or an
// organization's or team's members (by org or org/team). Teams are found by
// name, since member lists go by team ID.
export async function listMembers(source: { kind: "project" | "group"; ref: string }, query: string): Promise<UserRef[]> {
  let users: RawUser[];
  if (source.kind === "project") {
    users = await orEmpty(pages<RawUser>(`${await repoPath(Number(source.ref))}/collaborators`, {}));
  } else {
    const [org, team] = source.ref.split("/");
    if (!team) users = await orEmpty(pages<RawUser>(`/orgs/${org}/members`, {}));
    else {
      const found = await gt<{ data: { id: number; name: string }[] }>(`/orgs/${org}/teams/search`, { q: team }).catch(() => ({
        data: [],
      }));
      const id = found.data.find((t) => t.name.toLowerCase() === team.toLowerCase())?.id;
      users = id === undefined ? [] : await orEmpty(pages<RawUser>(`/teams/${id}/members`, {}));
    }
  }
  const q = query.toLowerCase();
  return users
    .filter((u) => u.login.toLowerCase().includes(q) || (u.full_name ?? "").toLowerCase().includes(q))
    .map((u) => ({ id: u.id, username: u.login, name: u.full_name ?? "" }));
}

export async function getUser(id: number): Promise<{ id: number; username: string }> {
  const res = await gt<{ data: RawUser[] }>("/users/search", { uid: String(id) });
  const u = res.data.find((x) => x.id === id);
  if (!u) throw new ForgeError(404);
  return { id: u.id, username: u.login };
}

type RawPR = {
  number: number;
  title: string;
  body: string | null;
  user: { id: number; login: string };
  html_url: string;
  merged: boolean;
  merged_at: string | null;
  closed_at: string | null;
  merge_commit_sha: string | null;
  head: { sha: string };
  base: { sha: string };
  merge_base?: string;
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
    merge_sha: pr.merge_commit_sha ?? "",
    changes_count: pr.changed_files === undefined ? null : String(pr.changed_files),
    description: pr.body ?? "",
    head_sha: pr.head.sha,
    base_sha: pr.merge_base || pr.base.sha,
  };
}

// listMergedMRs returns merged pull requests with merged_at in
// [mergedAfter, mergedBefore). The API can't list by merge date, so this
// reads closed pull requests, most recently closed first, and stops once
// they closed before mergedAfter (a pull request closes when it merges).
export async function listMergedMRs(repoId: number, f: MRFilter): Promise<MergedMR[]> {
  const after = f.mergedAfter ? new Date(f.mergedAfter).getTime() : -Infinity;
  const before = f.mergedBefore ? new Date(f.mergedBefore).getTime() : Infinity;
  const params: Record<string, string> = { state: "closed", sort: "recentclose" };
  if (f.targetBranch) params[(await getConfig()).forge === "forgejo" ? "base" : "base_branch"] = f.targetBranch;
  const closedAt = (pr: RawPR) => new Date(pr.closed_at ?? pr.merged_at ?? 0).getTime();
  const all = await pages<RawPR>(`${await repoPath(repoId)}/pulls`, params, (batch) => batch.every((pr) => closedAt(pr) >= after));
  const seen = new Set<number>();
  const out: MergedMR[] = [];
  for (const pr of all) {
    if (!pr.merged || !pr.merged_at || seen.has(pr.number)) continue;
    const t = new Date(pr.merged_at).getTime();
    if (t < after || t >= before) continue;
    seen.add(pr.number);
    out.push(toMergedMR(repoId, pr));
  }
  return out.sort((a, b) => a.iid - b.iid);
}

export async function getMR(repoId: number, number: number): Promise<MergedMR> {
  return toMergedMR(repoId, await gt<RawPR>(`${await repoPath(repoId)}/pulls/${number}`));
}

// getMRDiffs returns each file's change. The files endpoint has no patch
// text, so this splits the pull request's whole diff.
export async function getMRDiffs(repoId: number, number: number): Promise<FileDiff[]> {
  return splitGitDiff(await (await gtFetch(`${await repoPath(repoId)}/pulls/${number}.diff`)).text());
}

// unquote reads a path git wrote in C-style quotes ("a/\303\244.txt"),
// which it does for unusual characters.
function unquote(p: string): string {
  if (!p.startsWith('"')) return p;
  const bytes: number[] = [];
  const esc: Record<string, number> = { n: 10, t: 9, '"': 34, "\\": 92, a: 7, b: 8, f: 12, r: 13, v: 11 };
  const s = p.slice(1, -1);
  for (let i = 0; i < s.length; i++) {
    if (s[i] !== "\\") {
      bytes.push(...new TextEncoder().encode(s[i]));
      continue;
    }
    const oct = /^[0-7]{3}/.exec(s.slice(i + 1));
    if (oct) {
      bytes.push(parseInt(oct[0], 8));
      i += 3;
    } else {
      bytes.push(esc[s[i + 1]] ?? s.charCodeAt(i + 1));
      i += 1;
    }
  }
  return new TextDecoder().decode(new Uint8Array(bytes));
}

// headerPath reads the path from a ---/+++ line: "a/x", "b/x", "/dev/null",
// maybe quoted, maybe followed by a tab.
function headerPath(rest: string): string | null {
  const p = unquote(rest.replace(/\t.*$/, ""));
  return p === "/dev/null" ? null : p.replace(/^[ab]\//, "");
}

// splitGitDiff turns a `git diff` of many files into one FileDiff per file,
// each diff starting at its first hunk, as GitLab gives them.
export function splitGitDiff(text: string): FileDiff[] {
  const out: FileDiff[] = [];
  const lines = text.split("\n");
  if (lines[lines.length - 1] === "") lines.pop();
  let i = 0;
  while (i < lines.length) {
    const start = /^diff --git (.+)$/.exec(lines[i]);
    if (!start) {
      i++;
      continue;
    }
    // The paths in "diff --git a/x b/x" are ambiguous when they hold spaces;
    // later headers say them plainly, so this is the last resort.
    const both = start[1];
    let oldPath: string;
    let newPath: string;
    const quoted = /^("(?:[^"\\]|\\.)*"|\S+) ("(?:[^"\\]|\\.)*"|\S+)$/.exec(both);
    if (quoted && (quoted[1].startsWith('"') || quoted[2].startsWith('"'))) {
      oldPath = unquote(quoted[1]).replace(/^a\//, "");
      newPath = unquote(quoted[2]).replace(/^b\//, "");
    } else {
      const half = both.slice(2, 2 + (both.length - 5) / 2);
      oldPath = newPath = both === `a/${half} b/${half}` ? half : both.replace(/^a\//, "").replace(/ b\/.*$/, "");
    }
    const f: FileDiff = { old_path: oldPath, new_path: newPath, diff: "", new_file: false, deleted_file: false, renamed_file: false };
    const body: string[] = [];
    for (i++; i < lines.length && !lines[i].startsWith("diff --git "); i++) {
      const l = lines[i];
      if (body.length > 0 || l.startsWith("@@")) {
        body.push(l);
        continue;
      }
      if (l.startsWith("new file mode")) f.new_file = true;
      else if (l.startsWith("deleted file mode")) f.deleted_file = true;
      else if (l.startsWith("rename from ")) {
        f.renamed_file = true;
        f.old_path = unquote(l.slice("rename from ".length));
      } else if (l.startsWith("rename to ")) f.new_path = unquote(l.slice("rename to ".length));
      else if (l.startsWith("--- ")) {
        const p = headerPath(l.slice(4));
        if (p !== null) f.old_path = p;
      } else if (l.startsWith("+++ ")) {
        const p = headerPath(l.slice(4));
        if (p !== null) f.new_path = p;
      }
    }
    if (f.new_file) f.old_path = f.new_path;
    if (f.deleted_file) f.new_path = f.old_path;
    f.diff = body.length ? `${body.join("\n")}\n` : "";
    out.push(f);
  }
  return out;
}

// getRawFile returns a file's text at a commit, for showing more context.
export async function getRawFile(repoId: number, path: string, ref: string): Promise<string> {
  const encoded = path.split("/").map(encodeURIComponent).join("/");
  return (await gtFetch(`${await repoPath(repoId)}/raw/${encoded}`, { ref })).text();
}

type RawCommit = { sha: string; html_url: string; commit: { message: string; author: { name: string; date: string } } };

export async function getMRCommits(repoId: number, number: number): Promise<Commit[]> {
  const raw = await pages<RawCommit>(`${await repoPath(repoId)}/pulls/${number}/commits`, { verification: "false", files: "false" });
  return raw.map((c) => ({
    id: c.sha,
    short_id: c.sha.slice(0, 7),
    title: c.commit.message.split("\n")[0],
    author_name: c.commit.author.name,
    created_at: c.commit.author.date,
    web_url: c.html_url,
  }));
}

type RawComment = { id: number; body: string; user: { login: string } | null; created_at: string };
type RawReview = { id: number; body: string | null; user: { login: string } | null; submitted_at: string | null; comments_count: number };
// position is the line in the new file, original_position in the old one;
// the other is 0.
type RawLineComment = RawComment & { path: string; position: number; original_position: number };

const note = (c: RawComment, position?: Note["position"]): Note => ({
  id: c.id,
  body: c.body,
  author: { username: c.user?.login ?? "ghost" },
  created_at: c.created_at,
  system: false,
  position: position ?? null,
});

// getMRDiscussions returns the pull request's comment threads: comments on
// lines of the diff, conversation comments, and review summaries that say
// something. A reply on a line is another comment on that line, so comments
// on the same line make one thread.
export async function getMRDiscussions(repoId: number, number: number): Promise<Discussion[]> {
  const repo = await repoPath(repoId);
  const [comments, reviews] = await Promise.all([
    pages<RawComment>(`${repo}/issues/${number}/comments`, {}),
    pages<RawReview>(`${repo}/pulls/${number}/reviews`, {}),
  ]);
  const lineComments = (
    await Promise.all(
      reviews.filter((r) => r.comments_count > 0).map((r) => gt<RawLineComment[]>(`${repo}/pulls/${number}/reviews/${r.id}/comments`)),
    )
  ).flat();
  lineComments.sort((a, b) => a.created_at.localeCompare(b.created_at));
  const threads = new Map<string, Discussion>();
  for (const c of lineComments) {
    const newSide = c.position > 0;
    const key = `${c.path}:${newSide ? "new" : "old"}:${newSide ? c.position : c.original_position}`;
    const position = newSide ? { new_path: c.path, new_line: c.position } : { old_path: c.path, old_line: c.original_position };
    const t = threads.get(key) ?? { id: `line-${c.id}`, notes: [] };
    t.notes.push(note(c, t.notes.length === 0 ? position : undefined));
    threads.set(key, t);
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
