// Browser-side GitLab client. MR data goes straight from GitLab to this page,
// using the rater's own token, and is never sent to the Pullabel server.
import { getConfig } from "../config";
import { forgeToken } from "../oauth";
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

type RawMR = Omit<MergedMR, "merge_sha" | "changes_count" | "head_sha" | "base_sha"> & {
  merge_commit_sha: string | null;
  squash_commit_sha: string | null;
  sha: string;
  changes_count?: string | null;
  description?: string | null;
  user_notes_count?: number;
  diff_refs?: { head_sha: string; base_sha: string; start_sha: string } | null;
};

// Fast-forward merges have no merge commit; squash merges have a squash commit.
export function pickMergeSha(mr: { merge_commit_sha: string | null; squash_commit_sha: string | null; sha: string }): string {
  return mr.merge_commit_sha ?? mr.squash_commit_sha ?? mr.sha;
}

function toMergedMR(raw: RawMR): MergedMR {
  return {
    project_id: raw.project_id,
    iid: raw.iid,
    title: raw.title,
    author: { id: raw.author.id, username: raw.author.username },
    merged_at: raw.merged_at,
    web_url: raw.web_url,
    merge_sha: pickMergeSha(raw),
    changes_count: raw.changes_count ?? null,
    description: raw.description ?? "",
    ...(raw.user_notes_count !== undefined && { comments: raw.user_notes_count }),
    head_sha: raw.diff_refs?.head_sha ?? raw.sha,
    base_sha: raw.diff_refs?.base_sha,
  };
}

async function gl<T>(path: string, params?: Record<string, string>): Promise<T> {
  return (await glFetch(path, params)).json() as Promise<T>;
}

async function glFetch(path: string, params?: Record<string, string>): Promise<Response> {
  const token = forgeToken();
  if (!token) unauthorized();
  const { forge_url } = await getConfig();
  const qs = params ? `?${new URLSearchParams(params)}` : "";
  const res = await fetch(`${forge_url}/api/v4${path}${qs}`, { headers: { Authorization: `Bearer ${token}` } });
  if (res.status === 401) unauthorized();
  if (!res.ok) throw new ForgeError(res.status);
  return res;
}

export function getProject(idOrPath: number | string) {
  return gl<{ id: number; path_with_namespace: string; web_url: string; default_branch?: string | null }>(
    `/projects/${encodeURIComponent(String(idOrPath))}`,
  );
}

const LIST_LIMIT = "100";

// listMyProjects returns projects the signed-in user is a member of, most
// recently active first, optionally filtered by a search string.
export async function listMyProjects(search: string): Promise<ProjectRef[]> {
  const params: Record<string, string> = { membership: "true", simple: "true", per_page: LIST_LIMIT, order_by: "last_activity_at" };
  if (search) params.search = search;
  const raw = await gl<ProjectRef[]>("/projects", params);
  return raw.map(({ id, path_with_namespace, web_url }) => ({ id, path_with_namespace, web_url }));
}

// listMyGroups returns groups the signed-in user belongs to (any role).
export async function listMyGroups(search: string): Promise<GroupRef[]> {
  const params: Record<string, string> = { min_access_level: "10", per_page: LIST_LIMIT, order_by: "name" };
  if (search) params.search = search;
  const raw = await gl<GroupRef[]>("/groups", params);
  return raw.map(({ id, full_path, web_url }) => ({ id, full_path, web_url }));
}

// listMembers returns the active members of a project (by ID) or group (by
// full path), including members inherited from parent groups.
export async function listMembers(source: { kind: "project" | "group"; ref: string }, query: string): Promise<UserRef[]> {
  const base = source.kind === "project" ? "/projects" : "/groups";
  const params: Record<string, string> = { per_page: LIST_LIMIT };
  if (query) params.query = query;
  const raw = await gl<(UserRef & { state: string })[]>(`${base}/${encodeURIComponent(source.ref)}/members/all`, params);
  return raw.filter((m) => m.state === "active").map(({ id, username, name }) => ({ id, username, name }));
}

// searchUsers finds active accounts on the instance by name or username.
export async function searchUsers(query: string): Promise<UserRef[]> {
  const q = query.trim();
  if (!q) return [];
  const raw = await gl<(UserRef & { state: string })[]>("/users", { search: q, active: "true", per_page: "10" });
  return raw.filter((u) => u.state === "active").map(({ id, username, name }) => ({ id, username, name }));
}

export async function getUser(id: number): Promise<{ id: number; username: string }> {
  const u = await gl<{ id: number; username: string }>(`/users/${id}`);
  return { id: u.id, username: u.username };
}

const PER_PAGE = 100;

// listMergedMRs returns merged MRs with merged_at in [mergedAfter, mergedBefore).
// GitLab can't filter by merge date, so updated_after narrows the listing
// (an MR is updated when it merges) and the exact range is applied here.
export async function listMergedMRs(projectId: number, f: MRFilter): Promise<MergedMR[]> {
  const out: MergedMR[] = [];
  const seen = new Set<number>();
  const after = f.mergedAfter ? new Date(f.mergedAfter).getTime() : -Infinity;
  const before = f.mergedBefore ? new Date(f.mergedBefore).getTime() : Infinity;
  for (let page = 1; ; page++) {
    const params: Record<string, string> = {
      state: "merged",
      per_page: String(PER_PAGE),
      page: String(page),
      // created_at never changes, so pages don't shift while we read them.
      order_by: "created_at",
      sort: "asc",
    };
    if (f.mergedAfter) params.updated_after = f.mergedAfter;
    if (f.targetBranch) params.target_branch = f.targetBranch;
    const batch = await gl<RawMR[]>(`/projects/${projectId}/merge_requests`, params);
    for (const raw of batch) {
      const t = new Date(raw.merged_at).getTime();
      if (t >= after && t < before && !seen.has(raw.iid)) {
        seen.add(raw.iid);
        out.push(toMergedMR(raw));
      }
    }
    if (batch.length < PER_PAGE) return out;
  }
}

export async function getMR(projectId: number, iid: number): Promise<MergedMR> {
  return toMergedMR(await gl<RawMR>(`/projects/${projectId}/merge_requests/${iid}`));
}

const DIFF_PAGE = 50;

// getMRDiffs returns every file's diff in an MR. GitLab before 15.7 has no
// /diffs endpoint; /changes has the same data in one response there.
export async function getMRDiffs(projectId: number, iid: number): Promise<FileDiff[]> {
  const out: FileDiff[] = [];
  try {
    for (let page = 1; ; page++) {
      const batch = await gl<FileDiff[]>(`/projects/${projectId}/merge_requests/${iid}/diffs`, {
        page: String(page),
        per_page: String(DIFF_PAGE),
      });
      out.push(...batch);
      if (batch.length < DIFF_PAGE) return out;
    }
  } catch (e) {
    if (!(e instanceof ForgeError && e.status === 404) || out.length) throw e;
    const r = await gl<{ changes: FileDiff[] }>(`/projects/${projectId}/merge_requests/${iid}/changes`);
    return r.changes;
  }
}

// getRawFile returns a file's text at a commit, for showing more context.
export async function getRawFile(projectId: number, path: string, ref: string): Promise<string> {
  return (await glFetch(`/projects/${projectId}/repository/files/${encodeURIComponent(path)}/raw`, { ref })).text();
}

// pages reads a list endpoint until a page comes back short.
async function pages<T>(path: string): Promise<T[]> {
  const out: T[] = [];
  for (let page = 1; ; page++) {
    const batch = await gl<T[]>(path, { per_page: String(PER_PAGE), page: String(page) });
    out.push(...batch);
    if (batch.length < PER_PAGE) return out;
  }
}

export function getMRCommits(projectId: number, iid: number): Promise<Commit[]> {
  return pages<Commit>(`/projects/${projectId}/merge_requests/${iid}/commits`);
}

// getMRDiscussions returns the MR's comment threads, without GitLab's
// automatic notes ("added 1 commit", "approved this merge request").
export async function getMRDiscussions(projectId: number, iid: number): Promise<Discussion[]> {
  const all = await pages<Discussion>(`/projects/${projectId}/merge_requests/${iid}/discussions`);
  return all.map((d) => ({ ...d, notes: d.notes.filter((n) => !n.system) })).filter((d) => d.notes.length > 0);
}
