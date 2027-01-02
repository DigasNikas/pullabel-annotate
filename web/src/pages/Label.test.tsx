import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, ApiError, type Answer, type Dataset, type ItemRef } from "../api";
import { getMR, getMRDiffs, ForgeError, type MergedMR } from "../forge";
import { SessionContext } from "../session";
import { testConfig } from "../test-helpers";
import Label from "./Label";

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));
vi.mock("../forge", async (orig) => ({ ...(await orig<typeof import("../forge")>()), getMR: vi.fn(), getMRDiffs: vi.fn() }));

const ME = 1;

const dataset = (over: Partial<Dataset> = {}): Dataset => ({
  id: "d1",
  name: "risk",
  source_project_ids: [42],
  owner_id: 9,
  keys: [
    { key: "low", retired: false },
    { key: "medium", retired: false },
    { key: "high", retired: false },
  ],
  members: [],
  role: "rater",
  can_manage: false,
  can_rate: true,
  can_export: false,
  hidden: [],
  progress: { items: 2, mine: 0, raters: 0, left: 2 },
  ...over,
});

const mr = (iid: number, authorId = 7): MergedMR => ({
  project_id: 42,
  iid,
  title: `Title ${iid}`,
  author: { id: authorId, username: `user${authorId}` },
  merged_at: "2026-06-01T00:00:00Z",
  web_url: `https://gitlab.example.com/acme/api/-/merge_requests/${iid}`,
  merge_sha: "abcdef1",
  head_sha: "1111111",
  changes_count: "3",
});

function setup(d: Dataset, queue: ItemRef[][], mrs: Record<number, MergedMR | Error>, forge: "gitlab" | "github" = "gitlab") {
  const queues = [...queue];
  vi.mocked(api.get).mockImplementation(async (path: string) => {
    if (path === "/api/datasets/d1") return d;
    if (path.startsWith("/api/datasets/d1/queue")) return { items: queues.shift() ?? [] };
    if (path === "/api/datasets/d1/mine") return mine;
    throw new Error(`unexpected GET ${path}`);
  });
  vi.mocked(api.send).mockResolvedValue(undefined);
  vi.mocked(getMR).mockImplementation(async (_p, iid) => {
    const m = mrs[iid];
    if (m instanceof Error) throw m;
    return m;
  });
  render(
    <SessionContext.Provider
      value={{
        user: { id: ME, username: "me", admin: false },
        cfg: testConfig({ forge }),
      }}
    >
      <MemoryRouter initialEntries={["/datasets/d1/label"]}>
        <Routes>
          <Route path="/datasets/:id/label" element={<Label />} />
        </Routes>
      </MemoryRouter>
    </SessionContext.Provider>,
  );
}

const ref = (iid: number): ItemRef => ({ project_id: 42, mr_iid: iid, merge_sha: "abcdef1", head_sha: "1111111" });

let mine: Answer[] = [];
const answer = (iid: number, label: string | null): Answer => ({
  project_id: 42,
  mr_iid: iid,
  merge_sha: "abcdef1",
  label,
  skipped: label === null,
  at: "2026-12-01T00:00:00Z",
});

beforeEach(() => {
  mine = [];
  vi.spyOn(window, "open").mockImplementation(() => null);
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

test("Label pressing 2 labels with second key", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  await userEvent.setup().keyboard("2");
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("PUT", "/api/datasets/d1/items/42/1/label", { key: "medium" }));
  await screen.findByText("Title 2");
});

test("Label clicking a key button labels", async () => {
  setup(dataset(), [[ref(1)]], { 1: mr(1) });
  await screen.findByText("Title 1");
  await userEvent.setup().click(screen.getByRole("button", { name: /high/ }));
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("PUT", "/api/datasets/d1/items/42/1/label", { key: "high" }));
  await screen.findByText(/Nothing left to label/);
});

test("Label s skips and o opens the MR", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  await user.keyboard("o");
  expect(window.open).toHaveBeenCalledWith("https://gitlab.example.com/acme/api/-/merge_requests/1", "_blank", "noopener");
  await user.keyboard("s");
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("POST", "/api/datasets/d1/items/42/1/skip"));
  await screen.findByText("Title 2");
});

test("Label shows the MR number in place of a hidden title", async () => {
  setup(dataset({ hidden: ["title"] }), [[ref(1)]], { 1: mr(1) });
  await screen.findByRole("heading", { name: "!1" });
  expect(screen.queryByText("Title 1")).toBeNull();
});

test("Label leaves out the author and merge date when hidden", async () => {
  setup(dataset({ hidden: ["author"] }), [[ref(1)]], { 1: mr(1) });
  await screen.findByText("Title 1");
  expect(screen.queryByText(/user7/)).toBeNull();
  expect(screen.queryByText(/merged/)).toBeNull();
});

test("Label without forge links has no way out to the forge, o included", async () => {
  setup(dataset({ hidden: ["forge_links"] }), [[ref(1)]], { 1: mr(1) });
  await screen.findByText("Title 1");
  expect(screen.queryByRole("link", { name: /Open in/ })).toBeNull();
  expect(screen.queryByRole("link", { name: /abcdef1/ })).toBeNull();
  expect(screen.getByText("abcdef1")).toBeTruthy();
  await userEvent.setup().keyboard("o");
  expect(window.open).not.toHaveBeenCalled();
});

test("Label counts your labels as you go", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText(/you've labeled 0/);
  await userEvent.setup().keyboard("1");
  await screen.findByText("Title 2");
  expect(screen.getByText(/you've labeled 1/)).toBeTruthy();
});

test("Label's bar fills with your progress through the dataset", async () => {
  setup(dataset({ progress: { items: 40, mine: 12, raters: 2, left: 28 } }), [[ref(1)]], { 1: mr(1) });
  const bar = await screen.findByRole("progressbar", { name: "Your progress in risk" });
  expect(bar.getAttribute("aria-valuenow")).toBe("12");
  expect(bar.getAttribute("aria-valuemax")).toBe("40");
  expect(bar.closest(".label-bar")!.getAttribute("style")).toContain("--done: 30%");
});

test("Label says file, not files, for one changed file", async () => {
  setup(dataset(), [[ref(1)]], { 1: { ...mr(1), changes_count: "1" } });
  await screen.findByText(/1 file changed/);
});

test("Label shows the rater's own MRs like any other", async () => {
  setup(dataset(), [[ref(1)]], { 1: mr(1, ME) });
  await screen.findByText("Title 1");
  await userEvent.setup().keyboard("1");
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("PUT", "/api/datasets/d1/items/42/1/label", { key: "low" }));
});

test("Label asks for the queue without an exclude list", async () => {
  setup(dataset(), [[ref(1)]], { 1: mr(1, ME) });
  await screen.findByText("Title 1");
  for (const [p] of vi.mocked(api.get).mock.calls) expect(p).not.toContain("exclude");
});

test("Label shows access message on 403 from GitLab", async () => {
  setup(dataset(), [[ref(1)]], { 1: new ForgeError(403) });
  await screen.findByText(/don't have access to this MR on GitLab/);
  expect(screen.queryByRole("button", { name: /low/ })).toBeNull();
  await userEvent.setup().click(screen.getByRole("button", { name: "Skip" }));
  // The owner's progress view counts MRs raters couldn't open.
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("POST", "/api/datasets/d1/items/42/1/skip", { reason: "no_access" }));
});

test("Label retired keys are not shown", async () => {
  setup(
    dataset({
      keys: [
        { key: "low", retired: true },
        { key: "medium", retired: false },
        { key: "high", retired: false },
      ],
    }),
    [[ref(1)]],
    { 1: mr(1) },
  );
  await screen.findByText("Title 1");
  expect(screen.queryByRole("button", { name: /low/ })).toBeNull();
  expect(screen.getByRole("button", { name: /1\s*medium/ })).toBeTruthy();
});

test("Label refetches the queue when the batch runs out", async () => {
  setup(dataset(), [[ref(1)], [ref(2)], []], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  await user.keyboard("1");
  await screen.findByText("Title 2");
  await user.keyboard("1");
  await screen.findByText(/Nothing left to label/);
});

test("Label moves on when the item filled up meanwhile (409)", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  vi.mocked(api.send).mockRejectedValueOnce(new ApiError(409, "conflict"));
  await screen.findByText("Title 1");
  await userEvent.setup().keyboard("1");
  await screen.findByText("Title 2");
});

test("Label ignores shortcuts when the queue is empty", async () => {
  setup(dataset(), [[]], {});
  await screen.findByText(/Nothing left to label/);
  await userEvent.setup().keyboard("s1o");
  expect(api.send).not.toHaveBeenCalled();
  expect(window.open).not.toHaveBeenCalled();
});

test("Label tells the rater when an item filled up meanwhile and reloads keys", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  vi.mocked(api.send).mockRejectedValueOnce(new ApiError(409, "conflict"));
  await screen.findByText("Title 1");
  await userEvent.setup().keyboard("1");
  await screen.findByText("Title 2");
  expect(screen.getByText(/wasn't saved/)).toBeTruthy();
  expect(vi.mocked(api.get).mock.calls.filter(([p]) => p === "/api/datasets/d1")).toHaveLength(2);
});

test("Label ignores a second keypress while the queue refills", async () => {
  let releaseQueue: ((v: { items: ItemRef[] }) => void) | null = null;
  setup(dataset(), [[ref(1)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  vi.mocked(api.get).mockImplementation(async (path: string) => {
    if (path === "/api/datasets/d1") return dataset();
    return new Promise((resolve) => (releaseQueue = resolve as typeof releaseQueue));
  });
  const user = userEvent.setup();
  await user.keyboard("1");
  await waitFor(() => expect(api.send).toHaveBeenCalledTimes(1));
  await user.keyboard("3");
  await waitFor(() => expect(releaseQueue).not.toBeNull());
  releaseQueue!({ items: [ref(2)] });
  await screen.findByText("Title 2");
  expect(api.send).toHaveBeenCalledTimes(1);
  expect(api.send).toHaveBeenCalledWith("PUT", "/api/datasets/d1/items/42/1/label", { key: "low" });
});

test("Label says when you've labeled everything", async () => {
  setup(dataset({ progress: { items: 2, mine: 2, raters: 1, left: 0 } }), [[]], {});
  await screen.findByText(/You've labeled all 2 MRs/);
});

test("Label shows the commit being labeled, linked to its diff on GitLab", async () => {
  const sha = "4b6d3f09c41e0b7a2d84f61c3e5b0a7d9f2e8c1a";
  setup(dataset(), [[{ ...ref(1), merge_sha: sha }]], { 1: { ...mr(1), merge_sha: sha } });
  const link = await screen.findByRole("link", { name: /4b6d3f0/ });
  expect(link.getAttribute("href")).toBe(`https://gitlab.example.com/acme/api/-/commit/${sha}`);
  expect(screen.queryByRole("alert")).toBeNull();
});

test("Label won't label an MR whose commit changed since it was added, but lets you skip it", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: { ...mr(1), merge_sha: "9999999aaaa" }, 2: mr(2) });
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toMatch(/abcdef1/);
  expect(alert.textContent).toMatch(/9999999/);
  expect(screen.queryByRole("button", { name: /low/ })).toBeNull();
  const user = userEvent.setup();
  await user.keyboard("1");
  expect(api.send).not.toHaveBeenCalled();
  await user.keyboard("s");
  await screen.findByText("Title 2");
  expect(api.send).toHaveBeenCalledWith("POST", "/api/datasets/d1/items/42/1/skip");
  // The link still points at the stored commit: that's what the label refers to.
  expect(screen.getByRole("link", { name: /abcdef1/ }).getAttribute("href")).toBe("https://gitlab.example.com/acme/api/-/commit/abcdef1");
});

test("Label won't label an MR whose head commit changed since it was added", async () => {
  setup(dataset(), [[ref(1)]], { 1: { ...mr(1), head_sha: "2222222" } });
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toMatch(/1111111/);
  expect(alert.textContent).toMatch(/2222222/);
  expect(screen.queryByRole("button", { name: /low/ })).toBeNull();
});

test("Label: u takes back the last label and brings that MR back", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  await user.keyboard("1");
  await screen.findByText("Title 2");
  expect(screen.getByText(/you've labeled 1 of/)).toBeTruthy();
  await user.keyboard("u");
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("DELETE", "/api/datasets/d1/items/42/1/label"));
  await screen.findByText("Title 1");
  expect(screen.getByText(/you've labeled 0 of/)).toBeTruthy();
  // Then label it again, differently.
  await user.keyboard("3");
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("PUT", "/api/datasets/d1/items/42/1/label", { key: "high" }));
});

// The line goes with Undo, so it stays until there's another answer to undo.
test("Label says what Undo would take back, also while the next answer is saved", async () => {
  setup(dataset(), [[ref(1), ref(2), ref(3)]], { 1: mr(1), 2: mr(2), 3: mr(3) });
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  await user.keyboard("1");
  await screen.findByText("Title 2");
  const line = () => screen.getByRole("button", { name: /Undo/ }).parentElement!.textContent;
  expect(line()).toMatch(/!1 labeled low/);
  let refuse: (why: Error) => void = () => {};
  vi.mocked(api.send).mockReturnValueOnce(new Promise((_, no) => (refuse = no)));
  await user.keyboard("2");
  await screen.findByRole("button", { name: /medium/, pressed: true });
  expect(line()).toMatch(/!1 labeled low/);
  refuse(new Error("no connection"));
  await screen.findByText(/no connection/);
  expect(line()).toMatch(/!1 labeled low/);
  await user.keyboard("3");
  await screen.findByText("Title 3");
  expect(line()).toMatch(/!2 labeled high/);
  // The count has a line to itself: it stays where it is when Undo comes.
  expect(line()).not.toMatch(/you've labeled/);
});

test("Label: Undo works after the last MR too, and takes back a skip", async () => {
  setup(dataset(), [[ref(1)], []], { 1: mr(1) });
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  await user.keyboard("s");
  await screen.findByText(/Nothing left to label/);
  await user.click(screen.getByRole("button", { name: /Undo/ }));
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("DELETE", "/api/datasets/d1/items/42/1/skip"));
  await screen.findByText("Title 1");
});

test("Label links to the rater's own answers", async () => {
  setup(dataset(), [[ref(1)]], { 1: mr(1) });
  await screen.findByText("Title 1");
  expect(screen.getByRole("link", { name: "Your labels" }).getAttribute("href")).toBe("/datasets/d1/mine");
});

test("Label shows which label was chosen before moving on, and confirms it", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  await userEvent.setup().keyboard("2");
  // The pressed tape is marked while the answer is saved; the MR is still on screen.
  const chosen = await screen.findByRole("button", { name: /medium/, pressed: true });
  expect(chosen.className).toContain("chosen");
  expect(screen.getByText("Title 1")).toBeTruthy();
  await screen.findByText("Title 2");
  expect(screen.getByRole("status").textContent).toMatch(/!1 labeled medium/);
});

test("Label confirms a skip too", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  await userEvent.setup().keyboard("s");
  await screen.findByText("Title 2");
  expect(screen.getByRole("status").textContent).toMatch(/!1 skipped/);
});

test("Label links back to the datasets", async () => {
  setup(dataset(), [[ref(1)]], { 1: mr(1) });
  await screen.findByText("Title 1");
  expect(screen.getByRole("link", { name: /Datasets/ }).getAttribute("href")).toBe("/");
});

test("Label's done screen sums up your own answers and offers what's next", async () => {
  mine = [answer(1, "low"), answer(2, "low"), answer(3, "high"), answer(4, null)];
  setup(dataset({ progress: { items: 4, mine: 3, raters: 1, left: 1 } }), [[]], {});
  await screen.findByText(/Nothing left to label/);
  const summary = await screen.findByRole("list", { name: "Your answers" });
  expect(summary.textContent).toMatch(/low\s*×\s*2/);
  expect(summary.textContent).toMatch(/high\s*×\s*1/);
  expect(summary.textContent).not.toMatch(/medium/);
  expect(screen.getByText(/You skipped 1\. You can still label it from Your labels/)).toBeTruthy();
  expect(screen.getByRole("link", { name: "Review your labels" }).getAttribute("href")).toBe("/datasets/d1/mine");
  expect(screen.getByRole("link", { name: "Back to datasets" }).getAttribute("href")).toBe("/");
  expect(screen.queryByRole("link", { name: "See progress" })).toBeNull();
});

test("Label's done screen offers the progress view to whoever manages the dataset", async () => {
  mine = [answer(1, "low")];
  setup(dataset({ can_manage: true, progress: { items: 1, mine: 1, raters: 1, left: 0 } }), [[]], {});
  expect((await screen.findByRole("link", { name: "See progress" })).getAttribute("href")).toBe("/datasets/d1/progress");
});

test("Label says when a dataset has no MRs yet", async () => {
  setup(dataset({ can_manage: true, progress: { items: 0, mine: 0, raters: 1, left: 0 } }), [[]], {});
  await screen.findByText(/no merge requests to label yet/);
  expect(screen.getByRole("link", { name: "Add merge requests" }).getAttribute("href")).toBe("/datasets/d1/edit#mrs");
});

test("Label speaks GitHub on a GitHub server", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) }, "github");
  await screen.findByText("Title 1");
  expect(screen.getByRole("link", { name: /Open in GitHub/ })).toBeTruthy();
  expect(screen.getByText(/#\s*1\s+by/)).toBeTruthy();
  await userEvent.setup().keyboard("1");
  await screen.findByText("Title 2");
  expect(screen.getByRole("status").textContent).toMatch(/#1 labeled low/);
});

// Ticking "Viewed" leaves the focus in the tick box.
test("Label's shortcuts still work after marking a file as viewed", async () => {
  vi.mocked(getMRDiffs).mockResolvedValue([{ old_path: "a.go", new_path: "a.go", diff: "@@ -1 +1 @@\n-a\n+b\n" }]);
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("tab", { name: "Changes" }));
  await user.click(await screen.findByRole("checkbox", { name: "Viewed" }));
  await user.keyboard("2");
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("PUT", "/api/datasets/d1/items/42/1/label", { key: "medium" }));
  await screen.findByText("Title 2");
});

test("Label starts each MR at its top, and the one Undo brings back", async () => {
  const scroll = vi.spyOn(window, "scrollTo");
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  scroll.mockClear();
  await user.keyboard("2");
  await screen.findByText("Title 2");
  expect(scroll).toHaveBeenCalledExactlyOnceWith(0, 0);
  await user.keyboard("u");
  await screen.findByText("Title 1");
  expect(scroll).toHaveBeenCalledTimes(2);
});

test("Label names the project when the dataset has several", async () => {
  setup(dataset({ source_project_ids: [42, 43] }), [[ref(1)]], { 1: mr(1) });
  expect(await screen.findByText(/acme\/api!1 by user7/)).toBeTruthy();
  cleanup();
  setup(dataset({ source_project_ids: [42, 43], hidden: ["title"] }), [[ref(1)]], { 1: mr(1) });
  await screen.findByRole("heading", { name: "acme/api!1" });
  cleanup();
  setup(dataset(), [[ref(1)]], { 1: mr(1) });
  await screen.findByText("Title 1");
  expect(screen.queryByText(/acme\/api/)).toBeNull();
});

test("Label shows code in a title as code", async () => {
  setup(dataset(), [[ref(1)]], { 1: { ...mr(1), title: "Keep `--fill`" } });
  const title = await screen.findByRole("heading", { name: "Keep --fill" });
  expect(title.querySelector("code")?.textContent).toBe("--fill");
});

// Under the page's text, nobody saw it: the label bar covers the page's end.
test("Label says in the label bar that an answer wasn't saved", async () => {
  setup(dataset(), [[ref(1), ref(2)]], { 1: mr(1), 2: mr(2) });
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  vi.mocked(api.send).mockRejectedValueOnce(new Error("no connection"));
  await user.keyboard("2");
  const error = await screen.findByText(/no connection/);
  expect(error.closest(".label-bar")).toBeTruthy();
  expect(error.getAttribute("role")).toBe("alert");
  vi.mocked(api.send).mockRejectedValueOnce(new ApiError(409, "conflict"));
  await user.keyboard("2");
  await screen.findByText("Title 2");
  expect(screen.getByText(/wasn't saved/).closest(".label-bar")).toBeTruthy();
  expect(screen.queryByText(/no connection/)).toBeNull();
});
