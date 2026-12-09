import { expect, test } from "vitest";
import type { MergedMR } from "./forge";
import { revisionDrift } from "./revision";

const mr = (over: Partial<MergedMR> = {}): MergedMR => ({
  project_id: 42,
  iid: 1,
  title: "t",
  author: { id: 1, username: "a" },
  merged_at: "2026-06-01T00:00:00Z",
  web_url: "w",
  merge_sha: "abcdef1234",
  changes_count: null,
  head_sha: "1111111aaaa",
  ...over,
});
const item = { project_id: 42, mr_iid: 1, merge_sha: "abcdef1", head_sha: "1111111aaaa" };

test("revisionDrift: the same commits, even abbreviated, are no drift", () => {
  expect(revisionDrift(item, mr())).toBeNull();
  expect(revisionDrift({ ...item, merge_sha: "ABCDEF1234" }, mr())).toBeNull();
});

test("revisionDrift: a different merge or head commit is drift", () => {
  expect(revisionDrift(item, mr({ merge_sha: "9999999" }))).toEqual({ what: "merge", stored: "abcdef1", now: "9999999" });
  expect(revisionDrift(item, mr({ head_sha: "2222222" }))).toEqual({ what: "head", stored: "1111111aaaa", now: "2222222" });
});

test("revisionDrift: a commit the forge no longer reports can't be checked, so it's drift", () => {
  expect(revisionDrift(item, mr({ merge_sha: "" }))).toEqual({ what: "merge", stored: "abcdef1", now: "" });
  expect(revisionDrift(item, mr({ head_sha: undefined }))).toEqual({ what: "head", stored: "1111111aaaa", now: "" });
});

test("revisionDrift: MRs added before head commits were kept are checked on the merge commit only", () => {
  expect(revisionDrift({ ...item, head_sha: undefined }, mr({ head_sha: "2222222" }))).toBeNull();
});
