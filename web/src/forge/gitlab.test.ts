import { afterEach, beforeEach, expect, test, vi } from "vitest";
import {
  getMR,
  getProject,
  getUser,
  listMergedMRs,
  listMyGroups,
  listMyProjects,
  pickMergeSha,
  getMRCommits,
  getMRDiffs,
  getMRDiscussions,
  getRawFile,
  listMembers,
} from "./gitlab";
import { ForgeUnauthorized, setUnauthorizedHandler } from "./types";
import { testConfig } from "../test-helpers";

vi.mock("../config", () => ({
  getConfig: async () => testConfig(),
}));

function mr(iid: number, merged_at: string, extra: Record<string, unknown> = {}) {
  return {
    iid,
    project_id: 42,
    title: `MR ${iid}`,
    author: { id: 7, username: "alice" },
    merged_at,
    web_url: `https://gitlab.example.com/acme/api/-/merge_requests/${iid}`,
    merge_commit_sha: `aaaaaaa${iid}`,
    squash_commit_sha: null,
    sha: `bbbbbbb${iid}`,
    ...extra,
  };
}

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

beforeEach(() => {
  sessionStorage.setItem("pullabel.forge_token.f1", "tok");
  setUnauthorizedHandler(() => {});
});
afterEach(() => {
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

test("pickMergeSha prefers merge, then squash, then head sha", () => {
  expect(pickMergeSha({ merge_commit_sha: "m", squash_commit_sha: "s", sha: "h" })).toBe("m");
  expect(pickMergeSha({ merge_commit_sha: null, squash_commit_sha: "s", sha: "h" })).toBe("s");
  expect(pickMergeSha({ merge_commit_sha: null, squash_commit_sha: null, sha: "h" })).toBe("h");
});

test("listMergedMRs paginates until short page", async () => {
  const page1 = Array.from({ length: 100 }, (_, i) => mr(i + 1, "2026-06-01T00:00:00Z"));
  const page2 = Array.from({ length: 5 }, (_, i) => mr(i + 101, "2026-06-01T00:00:00Z"));
  const fetchMock = vi.fn(async (url: string) => json(new URL(url).searchParams.get("page") === "1" ? page1 : page2));
  vi.stubGlobal("fetch", fetchMock);
  const out = await listMergedMRs(42, {});
  expect(out).toHaveLength(105);
  expect(fetchMock).toHaveBeenCalledTimes(2);
  const u = new URL(fetchMock.mock.calls[0][0]);
  expect(u.pathname).toBe("/api/v4/projects/42/merge_requests");
  expect(u.searchParams.get("state")).toBe("merged");
  expect(u.searchParams.get("per_page")).toBe("100");
  const init = (fetchMock.mock.calls[0] as unknown as [string, RequestInit])[1];
  expect(new Headers(init.headers).get("Authorization")).toBe("Bearer tok");
  expect(out[0]).toMatchObject({ project_id: 42, iid: 1, merge_sha: "aaaaaaa1", changes_count: null });
});

// GitLab finds by merge date, which spares reading everything changed since:
// one day of 2021 in gitlab-org/gitlab-ui is 4 merge requests, not 2,816.
test("listMergedMRs lets GitLab search by merge date", async () => {
  const fetchMock = vi.fn(async () => json([mr(2, "2026-02-10T00:00:00Z")]));
  vi.stubGlobal("fetch", fetchMock);
  await listMergedMRs(42, { mergedAfter: "2026-02-01", mergedBefore: "2026-03-01" });
  const u = new URL((fetchMock.mock.calls[0] as unknown as [string])[0]);
  expect(u.searchParams.get("merged_after")).toBe("2026-02-01");
  expect(u.searchParams.get("merged_before")).toBe("2026-03-01");
  // For a GitLab that doesn't know those two and ignores them.
  expect(u.searchParams.get("updated_after")).toBe("2026-02-01");
});

test("listMergedMRs says how far it is, and stops when told to", async () => {
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    init?.signal?.throwIfAborted();
    const page = Number(new URL(url).searchParams.get("page"));
    return new Response(JSON.stringify(Array.from({ length: 100 }, (_, i) => mr(page * 100 + i, "2026-06-01T00:00:00Z"))), {
      headers: { Link: `<https://x/?page=${page + 1}>; rel="next", <https://x/?page=90>; rel="last"`, "X-Total": "9000" },
    });
  });
  vi.stubGlobal("fetch", fetchMock);
  const ctrl = new AbortController();
  const seen: [number, number | null][] = [];
  const search = listMergedMRs(
    42,
    {},
    {
      signal: ctrl.signal,
      onProgress: (read, total) => {
        seen.push([read, total]);
        if (read >= 500) ctrl.abort();
      },
    },
  );
  await expect(search).rejects.toThrow(/abort/i);
  expect(seen[0]).toEqual([100, 9000]);
  expect(fetchMock.mock.calls.length).toBeLessThan(15);
});

test("listMergedMRs filters merged_at range and passes filters", async () => {
  const fetchMock = vi.fn(async () =>
    json([
      mr(1, "2026-01-15T00:00:00Z"), // before range
      mr(2, "2026-02-10T00:00:00Z"),
      mr(3, "2026-03-01T00:00:00Z"), // at end bound: excluded
    ]),
  );
  vi.stubGlobal("fetch", fetchMock);
  const out = await listMergedMRs(42, { mergedAfter: "2026-02-01", mergedBefore: "2026-03-01", targetBranch: "main" });
  expect(out.map((m) => m.iid)).toEqual([2]);
  const u = new URL((fetchMock.mock.calls[0] as unknown as [string])[0]);
  expect(u.searchParams.get("updated_after")).toBe("2026-02-01");
  expect(u.searchParams.get("target_branch")).toBe("main");
});

test("encodes project paths", async () => {
  const fetchMock = vi.fn(async () => json({ id: 42, path_with_namespace: "acme/api", web_url: "x" }));
  vi.stubGlobal("fetch", fetchMock);
  await getProject("acme/api");
  expect((fetchMock.mock.calls[0] as unknown as [string])[0]).toBe("https://gitlab.example.com/api/v4/projects/acme%2Fapi");
});

test("getUser fetches a user by id", async () => {
  const fetchMock = vi.fn(async () => json({ id: 200, username: "uma", name: "Uma" }));
  vi.stubGlobal("fetch", fetchMock);
  expect(await getUser(200)).toEqual({ id: 200, username: "uma", name: "Uma" });
  expect((fetchMock.mock.calls[0] as unknown as [string])[0]).toBe("https://gitlab.example.com/api/v4/users/200");
});

test("getMR maps a single MR", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      json(
        mr(9, "2026-06-01T00:00:00Z", { changes_count: "12", merge_commit_sha: null, squash_commit_sha: "sss1111", user_notes_count: 4 }),
      ),
    ),
  );
  const m = await getMR(42, 9);
  expect(m).toMatchObject({ iid: 9, changes_count: "12", merge_sha: "sss1111", title: "MR 9", comments: 4 });
});

test("401 throws ForgeUnauthorized and calls the handler", async () => {
  const handler = vi.fn();
  setUnauthorizedHandler(handler);
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response("", { status: 401 })),
  );
  await expect(getProject(42)).rejects.toBeInstanceOf(ForgeUnauthorized);
  expect(handler).toHaveBeenCalledOnce();
});

test("missing token is treated as unauthorized without calling GitLab", async () => {
  sessionStorage.clear();
  const handler = vi.fn();
  setUnauthorizedHandler(handler);
  const fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
  await expect(getProject(42)).rejects.toBeInstanceOf(ForgeUnauthorized);
  expect(handler).toHaveBeenCalledOnce();
  expect(fetchMock).not.toHaveBeenCalled();
});

test("listMergedMRs pages in creation order and drops duplicates across pages", async () => {
  const page1 = Array.from({ length: 100 }, (_, i) => mr(i + 1, "2026-06-01T00:00:00Z"));
  const page2 = [mr(100, "2026-06-01T00:00:00Z"), mr(101, "2026-06-01T00:00:00Z")];
  const fetchMock = vi.fn(async (url: string) => json(new URL(url).searchParams.get("page") === "1" ? page1 : page2));
  vi.stubGlobal("fetch", fetchMock);
  const out = await listMergedMRs(42, {});
  expect(out).toHaveLength(101);
  const u = new URL((fetchMock.mock.calls[0] as unknown as [string])[0]);
  expect(u.searchParams.get("order_by")).toBe("created_at");
  expect(u.searchParams.get("sort")).toBe("asc");
});

test("listMyProjects asks for projects you're a member of", async () => {
  const fetchMock = vi.fn(async () => json([{ id: 42, path_with_namespace: "acme/api", web_url: "w", extra: 1 }]));
  vi.stubGlobal("fetch", fetchMock);
  expect(await listMyProjects("ap")).toEqual([{ id: 42, path_with_namespace: "acme/api", web_url: "w" }]);
  const u = new URL((fetchMock.mock.calls[0] as unknown as [string])[0]);
  expect(u.pathname).toBe("/api/v4/projects");
  expect(u.searchParams.get("membership")).toBe("true");
  expect(u.searchParams.get("search")).toBe("ap");
});

test("listMyGroups asks for groups you're a member of", async () => {
  const fetchMock = vi.fn(async () => json([{ id: 1, full_path: "acme/eng", web_url: "w", name: "eng" }]));
  vi.stubGlobal("fetch", fetchMock);
  expect(await listMyGroups("")).toEqual([{ id: 1, full_path: "acme/eng", web_url: "w" }]);
  const u = new URL((fetchMock.mock.calls[0] as unknown as [string])[0]);
  expect(u.pathname).toBe("/api/v4/groups");
  expect(u.searchParams.get("min_access_level")).toBe("10");
  expect(u.searchParams.has("search")).toBe(false);
});

test("listMembers reads a project's or group's members, inherited ones included, active only", async () => {
  const fetchMock = vi.fn(async () =>
    json([
      { id: 200, username: "uma", name: "Uma", state: "active" },
      { id: 201, username: "old", name: "Old", state: "blocked" },
    ]),
  );
  vi.stubGlobal("fetch", fetchMock);
  expect(await listMembers({ kind: "project", ref: "42" }, "u")).toEqual([{ id: 200, username: "uma", name: "Uma" }]);
  const u1 = new URL((fetchMock.mock.calls[0] as unknown as [string])[0]);
  expect(u1.pathname).toBe("/api/v4/projects/42/members/all");
  expect(u1.searchParams.get("query")).toBe("u");
  await listMembers({ kind: "group", ref: "acme/eng" }, "");
  const u2 = new URL((fetchMock.mock.calls[1] as unknown as [string])[0]);
  expect(u2.pathname).toBe("/api/v4/groups/acme%2Feng/members/all");
  expect(u2.searchParams.has("query")).toBe(false);
});

test("getMR carries the description and the head and base commits", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      json(mr(5, "2026-06-01T00:00:00Z", { description: "Why: retries", diff_refs: { head_sha: "h1", base_sha: "b1", start_sha: "s1" } })),
    ),
  );
  const got = await getMR(42, 5);
  expect(got.description).toBe("Why: retries");
  expect(got.head_sha).toBe("h1");
  expect(got.base_sha).toBe("b1");
});

test("getMRDiffs reads every page of an MR's file diffs", async () => {
  const file = (i: number) => ({
    old_path: `f${i}`,
    new_path: `f${i}`,
    diff: "@@ -1 +1 @@\n-a\n+b\n",
    new_file: false,
    renamed_file: false,
    deleted_file: false,
  });
  const fetchMock = vi.fn(async (url: string) => {
    const page = new URL(url).searchParams.get("page");
    return json(page === "1" ? Array.from({ length: 50 }, (_, i) => file(i)) : [file(50)]);
  });
  vi.stubGlobal("fetch", fetchMock);
  const files = await getMRDiffs(42, 5);
  expect(files).toHaveLength(51);
  expect(new URL((fetchMock.mock.calls[0] as unknown as [string])[0]).pathname).toBe("/api/v4/projects/42/merge_requests/5/diffs");
});

test("getMRDiffs falls back to /changes on GitLab versions without /diffs", async () => {
  const fetchMock = vi.fn(async (url: string) =>
    url.includes("/diffs") ? new Response("", { status: 404 }) : json({ changes: [{ old_path: "a", new_path: "a", diff: "" }] }),
  );
  vi.stubGlobal("fetch", fetchMock);
  expect((await getMRDiffs(42, 5)).map((f) => f.new_path)).toEqual(["a"]);
});

test("getRawFile reads a file's text at a commit", async () => {
  const fetchMock = vi.fn(async () => new Response("line 1\nline 2\n"));
  vi.stubGlobal("fetch", fetchMock);
  expect(await getRawFile(42, "cmd/main go/x.go", "h1")).toBe("line 1\nline 2\n");
  const u = new URL((fetchMock.mock.calls[0] as unknown as [string])[0]);
  expect(u.pathname).toBe("/api/v4/projects/42/repository/files/cmd%2Fmain%20go%2Fx.go/raw");
  expect(u.searchParams.get("ref")).toBe("h1");
});

test("getMRCommits and getMRDiscussions list an MR's commits and its human comments", async () => {
  const fetchMock = vi.fn(async (url: string) =>
    url.includes("/commits")
      ? json([{ id: "abc", short_id: "abc", title: "Fix", author_name: "Bo", created_at: "2026-06-01T00:00:00Z", web_url: "w" }])
      : json([
          {
            id: "d1",
            notes: [{ id: 1, body: "Looks risky", author: { username: "uma" }, created_at: "2026-06-01T00:00:00Z", system: false }],
          },
          {
            id: "d2",
            notes: [{ id: 2, body: "added 1 commit", author: { username: "bo" }, created_at: "2026-06-01T00:00:00Z", system: true }],
          },
        ]),
  );
  vi.stubGlobal("fetch", fetchMock);
  expect((await getMRCommits(42, 5)).map((c) => c.title)).toEqual(["Fix"]);
  const discussions = await getMRDiscussions(42, 5);
  expect(discussions).toHaveLength(1);
  expect(discussions[0].notes[0].body).toBe("Looks risky");
});

// A list endpoint with n items, served per_page at a time.
const paged =
  <T>(n: number, make: (i: number) => T) =>
  (u: URL) => {
    const page = Number(u.searchParams.get("page") ?? "1");
    const per = Number(u.searchParams.get("per_page") ?? "20");
    return json(Array.from({ length: Math.max(0, Math.min(per, n - (page - 1) * per)) }, (_, i) => make((page - 1) * per + i)));
  };

// What GitLab.com does with gitlab-org/cli!4439: it cuts a page of 100
// threads, then leaves out the ones the reader can't see.
test("getMRDiscussions goes on after a page GitLab left threads out of", async () => {
  const sizes = [64, 100, 9];
  const fetchMock = vi.fn(async (url: string) => {
    const page = Number(new URL(url).searchParams.get("page"));
    const threads = Array.from({ length: sizes[page - 1] }, (_, i) => ({
      id: `${page}-${i}`,
      notes: [{ id: page * 1000 + i, body: "x", author: { username: "uma" }, created_at: "2026-06-01T00:00:00Z", system: false }],
    }));
    const next = page < 3 ? `<https://x/?page=${page + 1}>; rel="next", ` : "";
    return new Response(JSON.stringify(threads), { headers: { Link: `${next}<https://x/?page=3>; rel="last"` } });
  });
  vi.stubGlobal("fetch", fetchMock);
  expect(await getMRDiscussions(42, 5)).toHaveLength(173);
});

test("listMembers reads the first hundred for a picker, and everyone when asked", async () => {
  const fetchMock = vi.fn(async (url: string) =>
    paged(230, (i) => ({ id: i, username: `u${i}`, name: `U ${i}`, state: "active" }))(new URL(url)),
  );
  vi.stubGlobal("fetch", fetchMock);
  expect(await listMembers({ kind: "group", ref: "acme" }, "")).toHaveLength(100);
  expect(fetchMock).toHaveBeenCalledTimes(1);
  expect(await listMembers({ kind: "group", ref: "acme" }, "", { everyone: true })).toHaveLength(230);
});

test("getMRCommits and getMRDiscussions read every page", async () => {
  const commits = paged(130, (i) => ({
    id: `c${i}`,
    short_id: `c${i}`,
    title: `T${i}`,
    author_name: "Bo",
    created_at: "2026-06-01T00:00:00Z",
    web_url: "w",
  }));
  const discussions = paged(240, (i) => ({
    id: `d${i}`,
    notes: [{ id: i, body: `n${i}`, author: { username: "uma" }, created_at: "2026-06-01T00:00:00Z", system: false }],
  }));
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const u = new URL(url);
      return u.pathname.endsWith("/commits") ? commits(u) : discussions(u);
    }),
  );
  expect(await getMRCommits(42, 5)).toHaveLength(130);
  const all = await getMRDiscussions(42, 5);
  expect(all).toHaveLength(240);
  expect(all[239].notes[0].body).toBe("n239");
});
