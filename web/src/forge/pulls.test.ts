import { expect, test, vi } from "vitest";
import { mergedInRange, repoPaths, toCommit, toMergedMR, toNote, type RawPR } from "./pulls";
import { ForgeError } from "./types";

const pr = (n: number, merged_at: string | null): RawPR => ({
  number: n,
  title: `PR ${n}`,
  body: null,
  user: { id: 7, login: "octo" },
  html_url: `h/${n}`,
  merged_at,
  merge_commit_sha: `m${n}`,
  head: { sha: `h${n}` },
  base: { sha: `b${n}` },
});

test("toMergedMR maps a pull request, with the base the caller picks", () => {
  expect(toMergedMR(42, { ...pr(5, "2026-05-01T00:00:00Z"), changed_files: 2 }, "mb5")).toEqual({
    project_id: 42,
    iid: 5,
    title: "PR 5",
    author: { id: 7, username: "octo" },
    merged_at: "2026-05-01T00:00:00Z",
    web_url: "h/5",
    merge_sha: "m5",
    changes_count: "2",
    description: "",
    head_sha: "h5",
    base_sha: "mb5",
  });
});

// Comment counts: the conversation's and the review's, where the forge says.
test("toMergedMR counts comments when the pull request carries them", () => {
  expect(toMergedMR(42, { ...pr(5, "2026-05-01T00:00:00Z"), comments: 3, review_comments: 2 }, "b").comments).toBe(5);
  expect(toMergedMR(42, { ...pr(5, "2026-05-01T00:00:00Z"), comments: 3 }, "b").comments).toBe(3);
  expect(toMergedMR(42, pr(5, "2026-05-01T00:00:00Z"), "b").comments).toBeUndefined();
});

test("mergedInRange keeps merged pull requests in [after, before), once each, by number", () => {
  const list = [
    pr(3, "2026-03-01T00:00:00Z"),
    pr(1, "2026-01-01T00:00:00Z"),
    pr(2, null),
    pr(3, "2026-03-01T00:00:00Z"),
    pr(4, "2026-04-01T00:00:00Z"),
  ];
  const got = mergedInRange(42, list, { mergedAfter: "2026-02-01T00:00:00Z", mergedBefore: "2026-04-01T00:00:00Z" }, (p) => p.base.sha);
  expect(got.map((m) => m.iid)).toEqual([3]);
  expect(mergedInRange(42, list, {}, (p) => p.base.sha).map((m) => m.iid)).toEqual([1, 3, 4]);
});

test("repoPaths looks each repository up once, and forgets failures", async () => {
  const lookup = vi.fn(async (id: number) => {
    if (id === 9) throw new ForgeError(404);
    return { full_name: `acme/r${id}` };
  });
  const path = repoPaths(lookup);
  expect(await path(1)).toBe("/repos/acme/r1");
  expect(await path(1)).toBe("/repos/acme/r1");
  await expect(path(9)).rejects.toBeInstanceOf(ForgeError);
  await expect(path(9)).rejects.toBeInstanceOf(ForgeError);
  expect(lookup).toHaveBeenCalledTimes(3);
});

test("toCommit and toNote", () => {
  expect(toCommit({ sha: "abcdef123", html_url: "u", commit: { message: "Fix\n\nmore", author: { name: "Bo", date: "d" } } })).toEqual({
    id: "abcdef123",
    short_id: "abcdef1",
    title: "Fix",
    author_name: "Bo",
    created_at: "d",
    web_url: "u",
  });
  expect(toNote({ id: 1, body: "hi", user: null, created_at: "t" })).toEqual({
    id: 1,
    body: "hi",
    author: { username: "ghost" },
    created_at: "t",
    system: false,
    position: null,
  });
});
