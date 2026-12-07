import { afterEach, beforeEach, expect, test, vi } from "vitest";
import {
  getMR,
  getProject,
  getUser,
  GitLabUnauthorized,
  listMergedMRs,
  listMyGroups,
  listMyProjects,
  pickMergeSha,
  listMembers,
  setUnauthorizedHandler,
} from "./gitlab";

vi.mock("./config", () => ({
  getConfig: async () => ({ forge: "gitlab", forge_url: "https://gitlab.example.com", client_id: "c", token_login: false }),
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
  sessionStorage.setItem("pullabel.gitlab_token", "tok");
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
  expect(await getUser(200)).toEqual({ id: 200, username: "uma" });
  expect((fetchMock.mock.calls[0] as unknown as [string])[0]).toBe("https://gitlab.example.com/api/v4/users/200");
});

test("getMR maps a single MR", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => json(mr(9, "2026-06-01T00:00:00Z", { changes_count: "12", merge_commit_sha: null, squash_commit_sha: "sss1111" }))));
  const m = await getMR(42, 9);
  expect(m).toMatchObject({ iid: 9, changes_count: "12", merge_sha: "sss1111", title: "MR 9" });
});

test("401 throws GitLabUnauthorized and calls the handler", async () => {
  const handler = vi.fn();
  setUnauthorizedHandler(handler);
  vi.stubGlobal("fetch", vi.fn(async () => new Response("", { status: 401 })));
  await expect(getProject(42)).rejects.toBeInstanceOf(GitLabUnauthorized);
  expect(handler).toHaveBeenCalledOnce();
});

test("missing token is treated as unauthorized without calling GitLab", async () => {
  sessionStorage.clear();
  const handler = vi.fn();
  setUnauthorizedHandler(handler);
  const fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
  await expect(getProject(42)).rejects.toBeInstanceOf(GitLabUnauthorized);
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
