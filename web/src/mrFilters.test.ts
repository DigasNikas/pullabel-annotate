import { expect, test } from "vitest";
import type { MergedMR } from "./forge";
import { applyFilters, authorsOf, filtersSummary, hasFilters, needsDetails, noFilters, type MRFilters } from "./mrFilters";

const mr = (iid: number, over: Partial<MergedMR> = {}): MergedMR => ({
  project_id: 42,
  iid,
  title: `MR ${iid}`,
  author: { id: 1, username: "alice" },
  merged_at: "2026-06-01T00:00:00Z",
  web_url: "",
  merge_sha: "abc",
  head_sha: "def",
  changes_count: "3",
  description: "Why",
  comments: 2,
  ...over,
});

const f = (over: Partial<MRFilters>): MRFilters => ({ ...noFilters, ...over });
const iids = (r: { kept: MergedMR[] }) => r.kept.map((m) => m.iid);

test("no filters keep everything", () => {
  const mrs = [mr(1), mr(2, { description: "" })];
  expect(hasFilters(noFilters)).toBe(false);
  expect(iids(applyFilters(mrs, noFilters))).toEqual([1, 2]);
});

test("title: any of the comma-separated words, case ignored, in or out", () => {
  const mrs = [mr(1, { title: "Bump lodash" }), mr(2, { title: "Revert retry" }), mr(3, { title: "Retry webhooks" })];
  expect(iids(applyFilters(mrs, f({ title: { mode: "exclude", text: "bump, REVERT" } })))).toEqual([3]);
  expect(iids(applyFilters(mrs, f({ title: { mode: "include", text: "retry" } })))).toEqual([2, 3]);
  expect(iids(applyFilters(mrs, f({ title: { mode: "include", text: " , " } })))).toEqual([1, 2, 3]);
});

test("title: a number, with or without its sign, is the MR with that number", () => {
  const mrs = [mr(4721), mr(47), mr(5, { title: "Node 4721 support" })];
  const by = (text: string) => iids(applyFilters(mrs, f({ title: { mode: "include", text } })));
  expect(by("!4721")).toEqual([4721]);
  expect(by("#47, 5")).toEqual([47, 5]);
  expect(by("4721")).toEqual([4721, 5]);
  expect(by("47")).toEqual([4721, 47, 5]); // "MR 4721" has 47 in it
});

test("authors: left out by ID; the list counts each author's MRs, most first", () => {
  const bot = { id: 9, username: "dependabot[bot]" };
  const mrs = [mr(1), mr(2, { author: bot }), mr(3, { author: bot })];
  expect(authorsOf(mrs)).toEqual([
    { id: 9, username: "dependabot[bot]", count: 2 },
    { id: 1, username: "alice", count: 1 },
  ]);
  expect(iids(applyFilters(mrs, f({ leftOutAuthors: [9] })))).toEqual([1]);
});

test("description: some text, not just spaces", () => {
  const mrs = [mr(1), mr(2, { description: "  \n" }), mr(3, { description: undefined })];
  expect(iids(applyFilters(mrs, f({ description: true })))).toEqual([1]);
});

test("comments and size: an MR the forge says nothing about doesn't match, and is counted", () => {
  const mrs = [
    mr(1, { comments: 0 }),
    mr(2, { comments: 3 }),
    mr(3, { comments: undefined }),
    mr(4, { changes_count: "40" }),
    mr(5, { changes_count: null }),
  ];
  const comments = applyFilters(mrs, f({ comments: { on: true, min: 2 } }));
  expect(iids(comments)).toEqual([2, 4, 5]);
  expect(comments.unknown).toBe(1);
  const size = applyFilters(mrs, f({ files: { min: "2", max: "30" } }));
  expect(iids(size)).toEqual([1, 2, 3]);
  expect(size.unknown).toBe(1);
  expect(iids(applyFilters([mr(6, { changes_count: "1000+" })], f({ files: { min: "500", max: "" } })))).toEqual([6]);
});

test("needsDetails lists the MRs a turned-on filter can't decide yet", () => {
  const mrs = [mr(1), mr(2, { comments: undefined }), mr(3, { changes_count: null })];
  expect(needsDetails(mrs, noFilters)).toEqual([]);
  expect(needsDetails(mrs, f({ comments: { on: true, min: 1 } })).map((m) => m.iid)).toEqual([2]);
  expect(needsDetails(mrs, f({ files: { min: "", max: "10" } })).map((m) => m.iid)).toEqual([3]);
});

// The history keeps what was filtered on, never the words or the names.
test("filtersSummary records the filters without free text", () => {
  const s = filtersSummary(
    f({
      title: { mode: "exclude", text: "Bump" },
      leftOutAuthors: [9, 10],
      description: true,
      comments: { on: true, min: 2 },
      files: { min: "", max: "30" },
    }),
    12,
  );
  expect(s).toEqual({ title: "exclude", authors_left_out: 2, description: true, min_comments: 2, max_files: 30, matched: 12 });
  expect(JSON.stringify(s)).not.toContain("Bump");
  expect(filtersSummary(noFilters, 7)).toBeNull();
});
