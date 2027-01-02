import { afterEach, beforeEach, expect, test, vi } from "vitest";
import {
  getMR,
  getMRCommits,
  getMRDiffs,
  getMRDiscussions,
  getProject,
  getRawFile,
  getUser,
  listMembers,
  listMergedMRs,
  listMyGroups,
  listMyProjects,
  searchUsers,
} from "./github";
import { ForgeUnauthorized, setUnauthorizedHandler } from "./types";
import { testConfig } from "../test-helpers";

vi.mock("../config", () => ({
  getConfig: async () => testConfig({ forge: "github", forge_url: "https://github.com", api_url: "https://api.github.com" }),
}));

const json = (body: unknown, init?: ResponseInit) => new Response(JSON.stringify(body), { status: 200, ...init });

// A fake GitHub: repository 42 is acme/api. Handlers see path and query.
function fake(routes: Record<string, (q: URLSearchParams, init?: RequestInit) => Response>) {
  const calls: { path: string; query: URLSearchParams; init?: RequestInit }[] = [];
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    const u = new URL(url);
    calls.push({ path: u.pathname, query: u.searchParams, init });
    if (u.pathname === "/repositories/42")
      return json({ id: 42, full_name: "acme/api", html_url: "https://github.com/acme/api", default_branch: "main" });
    const h = routes[u.pathname];
    return h ? h(u.searchParams, init) : new Response("", { status: 404 });
  });
  vi.stubGlobal("fetch", fn);
  return calls;
}

const pr = (n: number, merged_at: string | null, updated_at = merged_at ?? "2026-01-01T00:00:00Z") => ({
  number: n,
  title: `PR ${n}`,
  body: "Why",
  user: { id: 7, login: "octo" },
  html_url: `https://github.com/acme/api/pull/${n}`,
  merged_at,
  updated_at,
  merge_commit_sha: `sha${n}`,
  head: { sha: `head${n}` },
  base: { sha: `base${n}` },
});

beforeEach(() => sessionStorage.setItem("pullabel.forge_token.f1", "ghu_tok"));
afterEach(() => {
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

test("GitHub calls carry the token and the API version, and repositories are looked up by ID", async () => {
  const calls = fake({});
  const p = await getProject(42);
  expect(p).toEqual({ id: 42, path_with_namespace: "acme/api", web_url: "https://github.com/acme/api", default_branch: "main" });
  const headers = calls[0].init?.headers as Record<string, string>;
  expect(headers.Authorization).toBe("Bearer ghu_tok");
  expect(headers["X-GitHub-Api-Version"]).toBe("2022-11-28");
});

test("GitHub: an expired token sends the user back to sign in", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response("", { status: 401 })),
  );
  const onUnauthorized = vi.fn();
  setUnauthorizedHandler(onUnauthorized);
  await expect(getProject(42)).rejects.toBeInstanceOf(ForgeUnauthorized);
  expect(onUnauthorized).toHaveBeenCalled();
});

test("GitHub merged pull requests: only merged ones, in the date range, reading back only as far as needed", async () => {
  const calls = fake({
    "/repos/acme/api/pulls": (q) => {
      expect(q.get("state")).toBe("closed");
      expect(q.get("sort")).toBe("updated");
      expect(q.get("direction")).toBe("desc");
      expect(q.get("base")).toBe("main");
      if (q.get("page") === "1")
        return json([
          pr(5, "2026-05-01T00:00:00Z"),
          pr(4, null, "2026-04-20T00:00:00Z"), // closed without merging
          ...Array.from({ length: 97 }, (_, i) => pr(1000 + i, "2026-03-15T00:00:00Z")),
          pr(3, "2026-01-15T00:00:00Z"), // updated before the range: the last page needed
        ]);
      return json([pr(2, "2025-12-01T00:00:00Z")]);
    },
  });
  const got = await listMergedMRs(42, { mergedAfter: "2026-02-01", mergedBefore: "2026-04-30", targetBranch: "main" });
  expect(got.map((m) => m.iid)).toEqual(Array.from({ length: 97 }, (_, i) => 1000 + i));
  expect(got[0]).toMatchObject({ project_id: 42, merge_sha: "sha1000", head_sha: "head1000", author: { id: 7, username: "octo" } });
  expect(calls.filter((c) => c.path.endsWith("/pulls")).length).toBe(1);
});

test("GitHub pull request: one call, with its changed file count", async () => {
  fake({ "/repos/acme/api/pulls/5": () => json({ ...pr(5, "2026-05-01T00:00:00Z"), changed_files: 3 }) });
  expect(await getMR(42, 5)).toMatchObject({
    iid: 5,
    title: "PR 5",
    changes_count: "3",
    description: "Why",
    head_sha: "head5",
    base_sha: "base5",
  });
});

test("GitHub files become diffs, with their kind", async () => {
  fake({
    "/repos/acme/api/pulls/5/files": () =>
      json([
        { filename: "a.go", status: "modified", additions: 1, deletions: 1, patch: "@@ -1 +1 @@\n-a\n+b" },
        { filename: "new.go", status: "added", additions: 1, deletions: 0, patch: "@@ -0,0 +1 @@\n+x" },
        { filename: "b.txt", previous_filename: "a.txt", status: "renamed", additions: 0, deletions: 0 },
        { filename: "huge.json", status: "modified", additions: 9000, deletions: 10 },
        { filename: "logo.png", status: "added", additions: 0, deletions: 0 },
      ]),
  });
  const files = await getMRDiffs(42, 5);
  expect(files[0]).toMatchObject({ new_path: "a.go", diff: "@@ -1 +1 @@\n-a\n+b\n", too_large: false });
  expect(files[1].new_file).toBe(true);
  expect(files[2]).toMatchObject({ old_path: "a.txt", new_path: "b.txt", renamed_file: true, too_large: false });
  expect(files[3].too_large).toBe(true);
  expect(files[4]).toMatchObject({ diff: "", too_large: false }); // binary
});

test("GitHub raw files come from the contents API at a commit", async () => {
  const calls = fake({ "/repos/acme/api/contents/cmd/my%20app/main.go": () => new Response("package main\n") });
  expect(await getRawFile(42, "cmd/my app/main.go", "head5")).toBe("package main\n");
  const c = calls.find((x) => x.path.includes("/contents/"))!;
  expect(c.query.get("ref")).toBe("head5");
  expect((c.init!.headers as Record<string, string>).Accept).toBe("application/vnd.github.raw");
});

test("GitHub commits and comment threads", async () => {
  fake({
    "/repos/acme/api/pulls/5/commits": () =>
      json([
        {
          sha: "abcdef1234",
          html_url: "u",
          commit: { message: "Fix retries\n\nLonger text", author: { name: "Octo", date: "2026-05-01T00:00:00Z" } },
        },
      ]),
    "/repos/acme/api/pulls/5/comments": () =>
      json([
        { id: 1, body: "Why 5?", user: { login: "uma" }, created_at: "2026-05-01T01:00:00Z", path: "retry.go", line: 12, side: "RIGHT" },
        {
          id: 2,
          body: "Load tests",
          user: { login: "octo" },
          created_at: "2026-05-01T02:00:00Z",
          path: "retry.go",
          line: 12,
          in_reply_to_id: 1,
        },
      ]),
    "/repos/acme/api/issues/5/comments": () =>
      json([{ id: 3, body: "Ship it", user: { login: "bo" }, created_at: "2026-05-01T00:30:00Z" }]),
    "/repos/acme/api/pulls/5/reviews": () =>
      json([
        { id: 4, body: "", user: { login: "bo" }, submitted_at: "2026-05-01T03:00:00Z", state: "APPROVED" },
        { id: 5, body: "Needs a test", user: { login: "uma" }, submitted_at: "2026-05-01T04:00:00Z", state: "COMMENTED" },
      ]),
  });
  expect(await getMRCommits(42, 5)).toEqual([
    { id: "abcdef1234", short_id: "abcdef1", title: "Fix retries", author_name: "Octo", created_at: "2026-05-01T00:00:00Z", web_url: "u" },
  ]);
  const threads = await getMRDiscussions(42, 5);
  expect(threads.map((t) => t.notes.map((n) => n.body))).toEqual([["Ship it"], ["Why 5?", "Load tests"], ["Needs a test"]]);
  expect(threads[1].notes[0].position).toEqual({ new_path: "retry.go", new_line: 12 });
});

test("GitHub groups are organizations and organization/team, and members come from them", async () => {
  const calls = fake({
    "/user/orgs": () => json([{ id: 1, login: "acme" }]),
    "/user/teams": () => json([{ id: 9, slug: "platform", html_url: "t", organization: { login: "acme" } }]),
    "/orgs/acme/teams/platform/members": () =>
      json([
        { id: 7, login: "octo" },
        { id: 8, login: "uma" },
      ]),
    "/repos/acme/api/collaborators": () => new Response("", { status: 403 }),
  });
  expect((await listMyGroups("")).map((g) => g.full_path)).toEqual(["acme", "acme/platform"]);
  expect(await listMembers({ kind: "group", ref: "acme/platform" }, "um")).toEqual([{ id: 8, username: "uma", name: "" }]);
  // Collaborators need push access to list; without it the list is empty.
  expect(await listMembers({ kind: "project", ref: "42" }, "")).toEqual([]);
  expect(calls.some((c) => c.path === "/orgs/acme/teams/platform/members")).toBe(true);
});

test("GitHub: an expired token is refreshed once and the call tried again", async () => {
  sessionStorage.setItem("pullabel.forge_refresh.f1", "ghr_r");
  const seen: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "/api/forge/refresh") return json({ access_token: "ghu_new", refresh_token: "ghr_s" });
      const auth = (init!.headers as Record<string, string>).Authorization;
      seen.push(auth);
      return auth === "Bearer ghu_new" ? json({ id: 42, full_name: "acme/api", html_url: "h" }) : new Response("", { status: 401 });
    }),
  );
  expect((await getProject(42)).path_with_namespace).toBe("acme/api");
  expect(seen).toEqual(["Bearer ghu_tok", "Bearer ghu_new"]);
});

// A list endpoint with n items, served 100 per page.
const paged =
  <T>(n: number, make: (i: number) => T) =>
  (q: URLSearchParams) => {
    const page = Number(q.get("page") ?? "1");
    const per = Number(q.get("per_page") ?? "30");
    return json(Array.from({ length: Math.max(0, Math.min(per, n - (page - 1) * per)) }, (_, i) => make((page - 1) * per + i)));
  };

test("GitHub pickers read past the first 100 repositories, organizations, teams and members", async () => {
  fake({
    "/user/repos": paged(250, (i) => ({ id: i, full_name: `acme/repo-${i}`, html_url: `h${i}` })),
    "/user/orgs": paged(150, (i) => ({ id: i, login: `org-${i}` })),
    "/user/teams": paged(120, (i) => ({ id: i, slug: `team-${i}`, html_url: "t", organization: { login: "acme" } })),
    "/orgs/acme/members": paged(230, (i) => ({ id: i, login: `user-${i}` })),
  });
  expect((await listMyProjects("repo-24")).map((p) => p.path_with_namespace)).toContain("acme/repo-249");
  const groups = await listMyGroups("");
  expect(groups).toHaveLength(270);
  expect(groups.map((g) => g.full_path)).toContain("org-149");
  expect(groups.map((g) => g.full_path)).toContain("acme/team-119");
  expect((await listMembers({ kind: "group", ref: "acme" }, "user-22")).map((u) => u.username)).toContain("user-229");
});

test("GitHub commits: every page", async () => {
  fake({
    "/repos/acme/api/pulls/5/commits": paged(180, (i) => ({
      sha: `sha${i}`,
      html_url: "u",
      commit: { message: `c${i}`, author: { name: "Octo", date: "2026-05-01T00:00:00Z" } },
    })),
  });
  expect(await getMRCommits(42, 5)).toHaveLength(180);
});

// Without type:user it finds organizations too, and one of those never signs in.
test("GitHub finds people by login through user search, a few at a time", async () => {
  const calls = fake({
    "/search/users": (q) => json({ items: q.get("q") === "digas in:login type:user" ? [{ id: 5, login: "DigasNikas" }] : [] }),
  });
  expect(await searchUsers("digas")).toEqual([{ id: 5, username: "DigasNikas", name: "" }]);
  expect(calls.find((c) => c.path === "/search/users")!.query.get("per_page")).toBe("10");
  expect(await searchUsers(" ")).toEqual([]);
});

test("GitHub: lists follow the Link header, and a search says how far it is", async () => {
  const sizes = [100, 80, 100, 5];
  fake({
    "/repos/acme/api/pulls": (q) => {
      const page = Number(q.get("page"));
      const from = sizes.slice(0, page - 1).reduce((a, b) => a + b, 0);
      const next = page < 4 ? `<https://api.github.com/x?page=${page + 1}>; rel="next", <https://api.github.com/x?page=4>; rel="last"` : "";
      return json(
        Array.from({ length: sizes[page - 1] }, (_, i) => pr(1 + from + i, "2026-03-15T00:00:00Z")),
        next ? { headers: { Link: next } } : {},
      );
    },
  });
  const progress = vi.fn();
  expect(await listMergedMRs(42, {}, { onProgress: progress })).toHaveLength(285);
  expect(progress.mock.calls[0]).toEqual([100, null]);
  expect(progress.mock.lastCall).toEqual([285, null]);
});

test("GitHub users are found by ID, with their name if they gave one", async () => {
  fake({
    "/user/7": () => json({ id: 7, login: "octo", name: "Octo Cat" }),
    "/user/8": () => json({ id: 8, login: "bo", name: null }),
  });
  expect(await getUser(7)).toEqual({ id: 7, username: "octo", name: "Octo Cat" });
  expect(await getUser(8)).toEqual({ id: 8, username: "bo", name: "" });
});
