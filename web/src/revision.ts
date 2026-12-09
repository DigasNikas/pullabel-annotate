import type { ItemRef } from "./api";
import type { MergedMR } from "./forge";

// A label refers to the revision stored when the MR was added. The page shows
// what the forge reports now, so the two must agree before anyone labels.
// What changed, if anything: the merge commit, or the head commit whose diff
// raters read. MRs added before head commits were kept are checked on the
// merge commit only.
export type Drift = { what: "merge" | "head"; stored: string; now: string } | null;

// SHAs may be stored abbreviated.
export function sameCommit(a: string, b: string): boolean {
  if (!a || !b) return false;
  const [x, y] = [a.toLowerCase(), b.toLowerCase()];
  return x.startsWith(y) || y.startsWith(x);
}

export function revisionDrift(item: ItemRef, mr: MergedMR): Drift {
  if (!sameCommit(item.merge_sha, mr.merge_sha)) return { what: "merge", stored: item.merge_sha, now: mr.merge_sha };
  if (item.head_sha && !sameCommit(item.head_sha, mr.head_sha ?? ""))
    return { what: "head", stored: item.head_sha, now: mr.head_sha ?? "" };
  return null;
}
