// Browser-side GitLab client. MR data goes straight from GitLab to this page,
// using the rater's own token, and is never sent to the Pullabel server.
import { getConfig } from "./config";
import { gitlabToken } from "./oauth";

export class GitLabUnauthorized extends Error {
  constructor() {
    super("GitLab session expired");
  }
}

export class GitLabError extends Error {
  constructor(public status: number) {
    super(`GitLab returned ${status}`);
  }
}

let onUnauthorized: () => void = () => {};

// The signed-in shell registers this to send the user back through sign-in.
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

export type MergedMR = {
  project_id: number;
  iid: number;
  title: string;
  author: { id: number; username: string };
  merged_at: string;
  web_url: string;
  merge_sha: string;
  changes_count: string | null;
};

type RawMR = Omit<MergedMR, "merge_sha" | "changes_count"> & {
  merge_commit_sha: string | null;
  squash_commit_sha: string | null;
  sha: string;
  changes_count?: string | null;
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
  };
}

async function gl<T>(path: string, params?: Record<string, string>): Promise<T> {
  const token = gitlabToken();
  if (!token) {
    onUnauthorized();
    throw new GitLabUnauthorized();
  }
  const { forge_url } = await getConfig();
  const qs = params ? `?${new URLSearchParams(params)}` : "";
  const res = await fetch(`${forge_url}/api/v4${path}${qs}`, { headers: { Authorization: `Bearer ${token}` } });
  if (res.status === 401) {
    onUnauthorized();
    throw new GitLabUnauthorized();
  }
  if (!res.ok) throw new GitLabError(res.status);
  return (await res.json()) as T;
}

export function getProject(idOrPath: number | string) {
  return gl<{ id: number; path_with_namespace: string; web_url: string }>(`/projects/${encodeURIComponent(String(idOrPath))}`);
}

export type ProjectRef = { id: number; path_with_namespace: string; web_url: string };
export type GroupRef = { id: number; full_path: string; web_url: string };
export type UserRef = { id: number; username: string; name: string };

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

export async function getUser(id: number): Promise<{ id: number; username: string }> {
  const u = await gl<{ id: number; username: string }>(`/users/${id}`);
  return { id: u.id, username: u.username };
}

export type MRFilter = { mergedAfter?: string; mergedBefore?: string; targetBranch?: string };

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
