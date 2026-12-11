// What the GitHub and Gitea/Forgejo clients share: both forges describe
// repositories, pull requests, commits and comments in nearly the same JSON.
// Each client keeps its own requests and paging; the mapping lives here.
import { ForgeError, type Commit, type MergedMR, type MRFilter, type Note } from "./types";

export type RawPR = {
  number: number;
  title: string;
  body: string | null;
  user: { id: number; login: string };
  html_url: string;
  merged_at: string | null;
  merge_commit_sha: string | null;
  head: { sha: string };
  base: { sha: string };
  changed_files?: number;
  comments?: number;
  review_comments?: number;
};

// toMergedMR maps a pull request. base is the commit its diff is taken
// against, which the forges report differently.
export function toMergedMR(repoId: number, pr: RawPR, base: string): MergedMR {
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
    ...(pr.comments !== undefined && { comments: pr.comments + (pr.review_comments ?? 0) }),
    head_sha: pr.head.sha,
    base_sha: base,
  };
}

// mergedInRange keeps the merged pull requests with merged_at in
// [mergedAfter, mergedBefore), each once (a list read page by page can repeat
// one), ordered by number.
export function mergedInRange<P extends RawPR>(repoId: number, prs: P[], f: MRFilter, base: (pr: P) => string): MergedMR[] {
  const after = f.mergedAfter ? new Date(f.mergedAfter).getTime() : -Infinity;
  const before = f.mergedBefore ? new Date(f.mergedBefore).getTime() : Infinity;
  const seen = new Set<number>();
  const out: MergedMR[] = [];
  for (const pr of prs) {
    if (!pr.merged_at || seen.has(pr.number)) continue;
    const t = new Date(pr.merged_at).getTime();
    if (t < after || t >= before) continue;
    seen.add(pr.number);
    out.push(toMergedMR(repoId, pr, base(pr)));
  }
  return out.sort((a, b) => a.iid - b.iid);
}

// repoPaths: datasets store repository IDs, which survive renames, but calls
// go by name, so each ID is looked up once. A failed lookup isn't kept.
export function repoPaths(lookup: (id: number) => Promise<{ full_name: string }>): (id: number) => Promise<string> {
  const names = new Map<number, Promise<string>>();
  return (id) => {
    let p = names.get(id);
    if (!p) {
      p = lookup(id).then((r) => `/repos/${r.full_name}`);
      p.catch(() => names.delete(id));
      names.set(id, p);
    }
    return p;
  };
}

export type RawCommit = { sha: string; html_url: string; commit: { message: string; author: { name: string; date: string } } };

export const toCommit = (c: RawCommit): Commit => ({
  id: c.sha,
  short_id: c.sha.slice(0, 7),
  title: c.commit.message.split("\n")[0],
  author_name: c.commit.author.name,
  created_at: c.commit.author.date,
  web_url: c.html_url,
});

export type RawComment = { id: number; body: string; user: { login: string } | null; created_at: string };

export const toNote = (c: RawComment, position?: Note["position"]): Note => ({
  id: c.id,
  body: c.body,
  author: { username: c.user?.login ?? "ghost" },
  created_at: c.created_at,
  system: false,
  position: position ?? null,
});

// orEmpty: a list the user may not see comes back empty.
export async function orEmpty<T>(p: Promise<T[]>): Promise<T[]> {
  try {
    return await p;
  } catch (e) {
    if (e instanceof ForgeError && (e.status === 403 || e.status === 404)) return [];
    throw e;
  }
}
