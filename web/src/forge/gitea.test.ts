import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { getConfig } from "../config";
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
  splitGitDiff,
} from "./gitea";
import { ForgeUnauthorized, setUnauthorizedHandler } from "./types";
import { testConfig } from "../test-helpers";

vi.mock("../config", () => ({ getConfig: vi.fn() }));

const gitea = testConfig({ forge: "gitea", forge_url: "https://gitea.example.com", api_url: "https://gitea.example.com/api/v1" });
const json = (body: unknown, init?: ResponseInit) => new Response(JSON.stringify(body), { status: 200, ...init });
// A list endpoint: its items on page 1, then an empty page, which ends a list.
const list = (items: unknown[]) => (q: URLSearchParams) => json(q.get("page") && q.get("page") !== "1" ? [] : items);

// A fake Gitea: repository 42 is acme/api. Handlers see the path below
// /api/v1 and the query.
function fake(routes: Record<string, (q: URLSearchParams, init?: RequestInit) => Response>) {
  const calls: { path: string; query: URLSearchParams; init?: RequestInit }[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = new URL(url);
      const path = u.pathname.replace(/^\/api\/v1/, "");
      calls.push({ path, query: u.searchParams, init });
      if (path === "/repositories/42")
        return json({ id: 42, full_name: "acme/api", html_url: "https://gitea.example.com/acme/api", default_branch: "main" });
      const h = routes[path];
      return h ? h(u.searchParams, init) : new Response("", { status: 404 });
    }),
  );
  return calls;
}

const pr = (n: number, merged_at: string | null, closed_at = merged_at ?? "2026-01-01T00:00:00Z") => ({
  number: n,
  title: `PR ${n}`,
  body: "Why",
  user: { id: 7, login: "octo" },
  html_url: `https://gitea.example.com/acme/api/pulls/${n}`,
  merged: merged_at !== null,
  merged_at,
  closed_at,
  merge_commit_sha: `sha${n}`,
  head: { sha: `head${n}` },
  base: { sha: `tip${n}` },
  merge_base: `base${n}`,
  changed_files: 2,
});

beforeEach(() => {
  vi.mocked(getConfig).mockResolvedValue(gitea);
  sessionStorage.setItem("pullabel.forge_token.f1", "tok");
});
afterEach(() => {
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

test("Gitea calls carry the token, and repositories are looked up by ID", async () => {
  const calls = fake({ "/repos/acme/web": () => json({ id: 43, full_name: "acme/web", html_url: "h", default_branch: "trunk" }) });
  expect(await getProject(42)).toEqual({
    id: 42,
    path_with_namespace: "acme/api",
    web_url: "https://gitea.example.com/acme/api",
    default_branch: "main",
  });
  expect((calls[0].init!.headers as Record<string, string>).Authorization).toBe("token tok");
  expect((await getProject("acme/web")).default_branch).toBe("trunk");
});

test("Gitea: an expired token with no way to refresh it sends the user back to sign in", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response("", { status: 401 })),
  );
  const onUnauthorized = vi.fn();
  setUnauthorizedHandler(onUnauthorized);
  await expect(getProject(42)).rejects.toBeInstanceOf(ForgeUnauthorized);
  expect(onUnauthorized).toHaveBeenCalled();
});

test("Gitea: an expired OAuth token is refreshed at Gitea once and the call tried again", async () => {
  sessionStorage.setItem("pullabel.forge_refresh.f1", "r1");
  const seen: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "https://gitea.example.com/login/oauth/access_token") {
        const body = new URLSearchParams(String(init?.body));
        expect(Object.fromEntries(body)).toEqual({ grant_type: "refresh_token", refresh_token: "r1", client_id: "c" });
        return json({ access_token: "new", refresh_token: "r2" });
      }
      const auth = (init!.headers as Record<string, string>).Authorization;
      seen.push(auth);
      return auth === "token new" ? json({ id: 42, full_name: "acme/api", html_url: "h" }) : new Response("", { status: 401 });
    }),
  );
  expect((await getProject(42)).path_with_namespace).toBe("acme/api");
  expect(seen).toEqual(["token tok", "token new"]);
  expect(sessionStorage.getItem("pullabel.forge_refresh.f1")).toBe("r2");
});

test("Gitea merged pull requests: only merged ones, in the date range, reading back only as far as needed", async () => {
  const calls = fake({
    "/repos/acme/api/pulls": (q) => {
      expect(q.get("state")).toBe("closed");
      expect(q.get("sort")).toBe("recentclose");
      expect(q.get("base_branch")).toBe("main");
      if (q.get("page") === "1")
        return json([
          pr(5, "2026-05-01T00:00:00Z"),
          pr(4, null, "2026-04-20T00:00:00Z"), // closed without merging
          pr(3, "2026-03-15T00:00:00Z"),
        ]);
      if (q.get("page") === "2") return json([pr(2, "2026-02-15T00:00:00Z"), pr(1, "2026-01-15T00:00:00Z")]); // closed before the range: the last page needed
      return json([pr(0, "2025-01-01T00:00:00Z")]);
    },
  });
  const got = await listMergedMRs(42, { mergedAfter: "2026-02-01", mergedBefore: "2026-04-30", targetBranch: "main" });
  expect(got.map((m) => m.iid)).toEqual([2, 3]);
  expect(got[0]).toEqual({
    project_id: 42,
    iid: 2,
    title: "PR 2",
    author: { id: 7, username: "octo" },
    merged_at: "2026-02-15T00:00:00Z",
    web_url: "https://gitea.example.com/acme/api/pulls/2",
    merge_sha: "sha2",
    changes_count: "2",
    description: "Why",
    head_sha: "head2",
    base_sha: "base2",
  });
  expect(calls.filter((c) => c.path.endsWith("/pulls")).length).toBe(2);
});

test("Forgejo filters pull requests by branch with base, not base_branch", async () => {
  vi.mocked(getConfig).mockResolvedValue({ ...gitea, forge: "forgejo", client_id: "", token_login: true });
  let query: URLSearchParams | undefined;
  fake({ "/repos/acme/api/pulls": (q) => ((query = q), json([])) });
  await listMergedMRs(42, { targetBranch: "main" });
  expect(query?.get("base")).toBe("main");
  expect(query?.has("base_branch")).toBe(false);
});

test("Gitea pull request: one call", async () => {
  fake({ "/repos/acme/api/pulls/5": () => json(pr(5, "2026-05-01T00:00:00Z")) });
  expect(await getMR(42, 5)).toMatchObject({
    iid: 5,
    title: "PR 5",
    changes_count: "2",
    description: "Why",
    head_sha: "head5",
    base_sha: "base5",
  });
});

const diff = [
  "diff --git a/a.go b/a.go",
  "index 1111111..2222222 100644",
  "--- a/a.go",
  "+++ b/a.go",
  "@@ -1,2 +1,2 @@",
  " package a",
  "-var x = 1",
  "+var x = 2",
  "diff --git a/new.go b/new.go",
  "new file mode 100644",
  "index 0000000..3333333",
  "--- /dev/null",
  "+++ b/new.go",
  "@@ -0,0 +1 @@",
  "+package new",
  "\\ No newline at end of file",
  "diff --git a/old.txt b/old.txt",
  "deleted file mode 100644",
  "index 4444444..0000000",
  "--- a/old.txt",
  "+++ /dev/null",
  "@@ -1 +0,0 @@",
  "-bye",
  "diff --git a/docs/a b.md b/docs/c d.md",
  "similarity index 100%",
  "rename from docs/a b.md",
  "rename to docs/c d.md",
  "diff --git a/logo.png b/logo.png",
  "new file mode 100644",
  "index 0000000..5555555",
  "Binary files /dev/null and b/logo.png differ",
  'diff --git "a/\\303\\244.txt" "b/\\303\\244.txt"',
  "index 6666666..7777777 100644",
  '--- "a/\\303\\244.txt"',
  '+++ "b/\\303\\244.txt"',
  "@@ -1 +1 @@",
  "-a",
  "+b",
  "",
].join("\n");

test("a pull request's diff splits into files, with their kind", () => {
  const files = splitGitDiff(diff);
  expect(files.map((f) => [f.old_path, f.new_path])).toEqual([
    ["a.go", "a.go"],
    ["new.go", "new.go"],
    ["old.txt", "old.txt"],
    ["docs/a b.md", "docs/c d.md"],
    ["logo.png", "logo.png"],
    ["ä.txt", "ä.txt"],
  ]);
  expect(files[0]).toEqual({
    old_path: "a.go",
    new_path: "a.go",
    diff: "@@ -1,2 +1,2 @@\n package a\n-var x = 1\n+var x = 2\n",
    new_file: false,
    deleted_file: false,
    renamed_file: false,
  });
  expect(files[1]).toMatchObject({ new_file: true, diff: "@@ -0,0 +1 @@\n+package new\n\\ No newline at end of file\n" });
  expect(files[2]).toMatchObject({ deleted_file: true, diff: "@@ -1 +0,0 @@\n-bye\n" });
  expect(files[3]).toMatchObject({ renamed_file: true, diff: "" });
  expect(files[4]).toMatchObject({ new_file: true, diff: "" }); // binary
  expect(files[5].diff).toBe("@@ -1 +1 @@\n-a\n+b\n");
});

test("Gitea diffs come from the pull request's .diff", async () => {
  fake({ "/repos/acme/api/pulls/5.diff": () => new Response(diff) });
  expect((await getMRDiffs(42, 5)).map((f) => f.new_path)).toEqual(["a.go", "new.go", "old.txt", "docs/c d.md", "logo.png", "ä.txt"]);
});

test("Gitea raw files come from the raw endpoint at a commit", async () => {
  const calls = fake({ "/repos/acme/api/raw/cmd/my%20app/main.go": () => new Response("package main\n") });
  expect(await getRawFile(42, "cmd/my app/main.go", "head5")).toBe("package main\n");
  expect(calls.find((x) => x.path.includes("/raw/"))!.query.get("ref")).toBe("head5");
});

test("Gitea commits and comment threads", async () => {
  const calls = fake({
    "/repos/acme/api/pulls/5/commits": list([
      {
        sha: "abcdef1234",
        html_url: "u",
        commit: { message: "Fix retries\n\nLonger text", author: { name: "Octo", date: "2026-05-01T00:00:00Z" } },
      },
    ]),
    "/repos/acme/api/issues/5/comments": list([{ id: 3, body: "Ship it", user: { login: "bo" }, created_at: "2026-05-01T00:30:00Z" }]),
    "/repos/acme/api/pulls/5/reviews": list([
      { id: 4, body: "", user: { login: "uma" }, submitted_at: "2026-05-01T01:00:00Z", state: "COMMENT", comments_count: 1 },
      {
        id: 5,
        body: "Needs a test",
        user: { login: "octo" },
        submitted_at: "2026-05-01T02:00:00Z",
        state: "REQUEST_CHANGES",
        comments_count: 1,
      },
      { id: 6, body: "", user: { login: "bo" }, submitted_at: "2026-05-01T03:00:00Z", state: "APPROVED", comments_count: 0 },
    ]),
    "/repos/acme/api/pulls/5/reviews/4/comments": () =>
      json([
        {
          id: 10,
          body: "Why 5?",
          user: { login: "uma" },
          created_at: "2026-05-01T01:00:00Z",
          path: "retry.go",
          position: 12,
          original_position: 0,
        },
      ]),
    "/repos/acme/api/pulls/5/reviews/5/comments": () =>
      json([
        {
          id: 11,
          body: "Load tests",
          user: { login: "octo" },
          created_at: "2026-05-01T02:00:00Z",
          path: "retry.go",
          position: 12,
          original_position: 0,
        },
        {
          id: 12,
          body: "Gone?",
          user: { login: "octo" },
          created_at: "2026-05-01T02:00:01Z",
          path: "old.go",
          position: 0,
          original_position: 3,
        },
      ]),
  });
  expect(await getMRCommits(42, 5)).toEqual([
    { id: "abcdef1234", short_id: "abcdef1", title: "Fix retries", author_name: "Octo", created_at: "2026-05-01T00:00:00Z", web_url: "u" },
  ]);
  const commitsCall = calls.find((c) => c.path.endsWith("/commits"))!;
  expect(commitsCall.query.get("files")).toBe("false");
  expect(commitsCall.query.get("verification")).toBe("false");

  const threads = await getMRDiscussions(42, 5);
  // Replies on Gitea are comments on the same line: they make one thread.
  expect(threads.map((t) => t.notes.map((n) => n.body))).toEqual([["Ship it"], ["Why 5?", "Load tests"], ["Needs a test"], ["Gone?"]]);
  expect(threads[1].notes[0].position).toEqual({ new_path: "retry.go", new_line: 12 });
  expect(threads[3].notes[0].position).toEqual({ old_path: "old.go", old_line: 3 });
  expect(calls.some((c) => c.path === "/repos/acme/api/pulls/5/reviews/6/comments")).toBe(false);
});

test("Gitea projects: the repositories the user owns or works on, found by name", async () => {
  const calls = fake({
    "/user": () => json({ id: 7, login: "octo" }),
    "/repos/search": (q) => {
      expect(Object.fromEntries(q)).toMatchObject({ q: "ap", uid: "7", sort: "updated", order: "desc" });
      return json({ ok: true, data: [{ id: 42, full_name: "acme/api", html_url: "h" }] });
    },
  });
  expect(await listMyProjects("ap")).toEqual([{ id: 42, path_with_namespace: "acme/api", web_url: "h" }]);
  expect(calls.length).toBe(2);
});

test("Gitea groups are organizations and organization/team, and members come from them", async () => {
  const calls = fake({
    "/user/orgs": list([{ id: 1, name: "acme", username: "acme" }]),
    "/user/teams": list([{ id: 9, name: "platform", organization: { id: 1, name: "acme", username: "acme" } }]),
    "/orgs/acme/teams/search": (q) => {
      expect(q.get("q")).toBe("platform");
      return json({
        ok: true,
        data: [
          { id: 90, name: "platform-old" },
          { id: 9, name: "platform" },
        ],
      });
    },
    "/teams/9/members": list([
      { id: 7, login: "octo", full_name: "Octo" },
      { id: 8, login: "uma", full_name: "Uma" },
    ]),
    "/orgs/acme/members": list([{ id: 7, login: "octo", full_name: "Octo" }]),
    "/repos/acme/api/collaborators": () => new Response("", { status: 403 }),
  });
  expect(await listMyGroups("")).toEqual([
    { id: 1, full_path: "acme", web_url: "https://gitea.example.com/acme" },
    { id: 9, full_path: "acme/platform", web_url: "https://gitea.example.com/org/acme/teams/platform" },
  ]);
  expect(await listMembers({ kind: "group", ref: "acme/platform" }, "um")).toEqual([{ id: 8, username: "uma", name: "Uma" }]);
  expect(await listMembers({ kind: "group", ref: "acme" }, "")).toEqual([{ id: 7, username: "octo", name: "Octo" }]);
  expect(await listMembers({ kind: "project", ref: "42" }, "")).toEqual([]);
  expect(calls.some((c) => c.path === "/teams/90/members")).toBe(false);
});

test("Gitea users are found by ID through user search", async () => {
  fake({
    "/users/search": (q) =>
      q.get("uid") === "7" ? json({ ok: true, data: [{ id: 7, login: "octo", full_name: "Octo Cat" }] }) : json({ ok: true, data: [] }),
  });
  expect(await getUser(7)).toEqual({ id: 7, username: "octo", name: "Octo Cat" });
});

// Codeberg's answer for a pull request with 3 comments and 2 reviews: the
// comments come whole for every page, and neither list has a Link header.
test("Gitea's and Forgejo's conversation comments show once each", async () => {
  const counted = (items: unknown[], total: number) => json(items, { headers: { "X-Total-Count": String(total) } });
  const talk = [1, 2, 3].map((id) => ({ id, body: `c${id}`, user: { login: "bo" }, created_at: `2026-05-01T0${id}:00:00Z` }));
  const review = (id: number) => ({
    id,
    body: `r${id}`,
    user: { login: "uma" },
    submitted_at: `2026-05-02T0${id}:00:00Z`,
    comments_count: 0,
  });
  const calls = fake({
    "/repos/acme/api/issues/5/comments": () => counted(talk, 3),
    "/repos/acme/api/pulls/5/reviews": (q) => counted(q.get("page") === "1" ? [review(1)] : q.get("page") === "2" ? [review(2)] : [], 2),
  });
  expect((await getMRDiscussions(42, 5)).map((d) => d.notes[0].body)).toEqual(["c1", "c2", "c3", "r1", "r2"]);
  expect(calls.filter((c) => c.path.endsWith("/issues/5/comments"))).toHaveLength(1);
});

// forgejo/forgejo has 10,769 closed pull requests: 216 pages.
test("Gitea: a search isn't cut off at 5,000 pull requests", async () => {
  fake({
    "/repos/acme/api/pulls": (q) => {
      const page = Number(q.get("page"));
      const items = Array.from({ length: 50 }, (_, i) => pr(20000 - (page - 1) * 50 - i, "2026-03-15T00:00:00Z"));
      const next = page < 120 ? `<https://x/?page=${page + 1}>; rel="next",` : "";
      return json(items, { headers: { Link: `${next}<https://x/?page=120>; rel="last"`, "X-Total-Count": "6000" } });
    },
  });
  const progress = vi.fn();
  expect(await listMergedMRs(42, {}, { onProgress: progress })).toHaveLength(6000);
  expect(progress.mock.lastCall).toEqual([6000, 6000]);
});
