import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, type Dataset, type ProgressReport } from "../api";
import { getMR, getUser, listMembers, type MergedMR } from "../forge";
import Progress from "./Progress";
import { SessionContext } from "../session";
import { testConfig } from "../test-helpers";

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));
vi.mock("../forge", async (orig) => ({
  ...(await orig<typeof import("../forge")>()),
  getMR: vi.fn(),
  getUser: vi.fn(),
  listMembers: vi.fn(),
}));

const dataset: Dataset = {
  id: "d1",
  name: "risk",
  source_project_ids: [42],
  owner_id: 9,
  keys: [{ key: "low", retired: false }],
  members: [
    { kind: "group", ref: "acme/eng" },
    { kind: "user", ref: "31" },
  ],
  role: "owner",
  can_manage: true,
  can_rate: false,
  can_export: true,
  hidden: [],
  progress: { items: 3, mine: 0, raters: 2, left: 3 },
};

const report: ProgressReport = {
  items: 3,
  raters: [
    { rater_id: 200, labeled: 1, skipped: 1 },
    { rater_id: 201, labeled: 2, skipped: 1 },
    { rater_id: 999, labeled: 1, skipped: 0 },
  ],
  mrs: [
    { project_id: 42, mr_iid: 1, merge_sha: "abcdef1", labels: 3, skips: 0, no_access: 0 },
    { project_id: 42, mr_iid: 2, merge_sha: "abcdef1", labels: 0, skips: 2, no_access: 1 },
    { project_id: 42, mr_iid: 3, merge_sha: "abcdef1", labels: 1, skips: 0, no_access: 0 },
    { project_id: 42, mr_iid: 4, merge_sha: "abcdef1", labels: 0, skips: 0, no_access: 0 },
  ].slice(0, 3),
};

const mr = (iid: number): MergedMR => ({
  project_id: 42,
  iid,
  title: `Title ${iid}`,
  author: { id: 7, username: "bo" },
  merged_at: "2026-06-01T00:00:00Z",
  web_url: `https://gitlab.example.com/acme/api/-/merge_requests/${iid}`,
  merge_sha: "abcdef1",
  head_sha: "1111111",
  changes_count: "3",
});

beforeEach(() => {
  vi.mocked(api.get).mockImplementation(async (path: string) => (path.endsWith("/progress") ? report : dataset));
  vi.mocked(listMembers).mockResolvedValue([
    { id: 200, username: "uma", name: "Uma" },
    { id: 201, username: "bo", name: "Bo" },
  ]);
  vi.mocked(getUser).mockImplementation(async (id) => ({ id, username: id === 31 ? "priya" : "old.timer", name: "" }));
  vi.mocked(getMR).mockImplementation(async (_p, iid) => mr(iid));
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function show() {
  render(
    <MemoryRouter initialEntries={["/datasets/d1/progress"]}>
      <Routes>
        <Route path="/datasets/:id/progress" element={<Progress />} />
      </Routes>
    </MemoryRouter>,
  );
}

test("Progress lists everyone expected to label, with where each of them is", async () => {
  show();
  const raters = await screen.findByRole("table", { name: "Raters" });
  await waitFor(() => expect(within(raters).getByText("@priya")).toBeTruthy());
  const row = (name: string) => within(raters).getByText(name).closest("tr") as HTMLElement;
  expect(row("@bo").textContent).toMatch(/Finished/);
  expect(row("@uma").textContent).toMatch(/1 left/);
  expect(row("@priya").textContent).toMatch(/Not started/);
  // Answered before being taken off the dataset.
  expect(row("@old.timer").textContent).toMatch(/No longer listed/);
});

// A GitLab group's members come a hundred at a time; a picker does with the
// first hundred, but here each of them counts.
test("Progress counts everyone in a big group", async () => {
  const all = Array.from({ length: 130 }, (_, i) => ({ id: 200 + i, username: `u${i}`, name: "" }));
  vi.mocked(listMembers).mockImplementation(async (_source, _query, o) => (o?.everyone ? all : all.slice(0, 100)));
  show();
  expect(await screen.findByText("1 of 131 people finished")).toBeTruthy();
  expect(screen.getByText("131 listed")).toBeTruthy();
});

test("Progress points at the MRs that need attention", async () => {
  show();
  expect(await screen.findByText(/2 of 3 have at least one label/)).toBeTruthy();
  const unlabeled = await screen.findByRole("region", { name: "No labels yet" });
  await waitFor(() => expect(within(unlabeled).getByText("Title 2")).toBeTruthy());
  expect(within(unlabeled).queryByText("Title 1")).toBeNull();
  const skipped = screen.getByRole("region", { name: "Skipped by 2 or more people" });
  await waitFor(() => expect(within(skipped).getByText("Title 2")).toBeTruthy());
  const blocked = screen.getByRole("region", { name: "Some people couldn't open them" });
  await waitFor(() => expect(within(blocked).getByText(/1 couldn't open/)).toBeTruthy());
  // Counts only: nobody's label is shown.
  expect(screen.queryByText("low")).toBeNull();
});

test("Progress pages long lists and asks GitLab only for the page on screen", async () => {
  const many: ProgressReport = {
    items: 60,
    raters: [],
    mrs: Array.from({ length: 60 }, (_, i) => ({ project_id: 42, mr_iid: i + 1, merge_sha: "abcdef1", labels: 0, skips: 0, no_access: 0 })),
  };
  vi.mocked(api.get).mockImplementation(async (path: string) => (path.endsWith("/progress") ? many : dataset));
  show();
  const unlabeled = await screen.findByRole("region", { name: "No labels yet" });
  await waitFor(() => expect(within(unlabeled).getByText("Title 25")).toBeTruthy());
  expect(within(unlabeled).queryByText("Title 26")).toBeNull();
  expect(within(unlabeled).getByText("1–25 of 60")).toBeTruthy();
  expect(vi.mocked(getMR).mock.calls.length).toBe(25);
  await userEvent.setup().click(within(unlabeled).getByRole("button", { name: "Next page" }));
  await waitFor(() => expect(within(unlabeled).getByText("Title 26")).toBeTruthy());
  expect(within(unlabeled).getByText("26–50 of 60")).toBeTruthy();
  expect(within(unlabeled).queryByText("Title 1")).toBeNull();
  expect((within(unlabeled).getByRole("button", { name: "Previous page" }) as HTMLButtonElement).disabled).toBe(false);
});

test("Progress shows labeling so far as bars", async () => {
  show();
  const labeled = await screen.findByRole("progressbar", { name: "Merge requests with a label" });
  expect(labeled.getAttribute("aria-valuenow")).toBe("2");
  expect(labeled.getAttribute("aria-valuemax")).toBe("3");
  const finished = await screen.findByRole("progressbar", { name: "People finished" });
  await waitFor(() => expect(finished.getAttribute("aria-valuenow")).toBe("1"));
  expect(finished.getAttribute("aria-valuemax")).toBe("3");
});

const github = {
  user: { id: 1, username: "octo", admin: false },
  cfg: testConfig({ forge: "github", forge_url: "https://github.com", api_url: "https://api.github.com" }),
};

test("on GitHub, Progress speaks of pull requests", async () => {
  render(
    <SessionContext.Provider value={github}>
      <MemoryRouter initialEntries={["/datasets/d1/progress"]}>
        <Routes>
          <Route path="/datasets/:id/progress" element={<Progress />} />
        </Routes>
      </MemoryRouter>
    </SessionContext.Provider>,
  );
  await screen.findByText(/Often a sign a pull request is hard to judge/);
  expect(document.body.textContent).not.toMatch(/merge request/i);
});

test("Progress names the project when the dataset has several", async () => {
  vi.mocked(api.get).mockImplementation(async (path: string) =>
    path.endsWith("/progress") ? report : { ...dataset, source_project_ids: [42, 43] },
  );
  vi.mocked(getMR).mockImplementation(async (_p, iid) => ({ ...mr(iid), title: "Keep `--fill`" }));
  show();
  const unlabeled = await screen.findByRole("region", { name: "No labels yet" });
  expect(await within(unlabeled).findByText("acme/api!2")).toBeTruthy();
  expect(within(unlabeled).getByRole("link", { name: "Keep --fill" }).querySelector("code")).toBeTruthy();
});

test("Progress says one thing at a time when every MR has a label", async () => {
  vi.mocked(api.get).mockImplementation(async (path: string) =>
    path.endsWith("/progress") ? { ...report, mrs: report.mrs.map((m) => ({ ...m, labels: 1 })) } : dataset,
  );
  show();
  const section = await screen.findByRole("region", { name: "No labels yet" });
  expect(within(section).getByText("All 3 have at least one label.")).toBeTruthy();
  expect(within(section).queryByText("Nobody has labeled these yet.")).toBeNull();
});

test("Progress speaks of pull requests on GitHub", async () => {
  render(
    <SessionContext.Provider value={{ user: { id: 9, username: "me", admin: false }, cfg: testConfig({ forge: "github" }) }}>
      <MemoryRouter initialEntries={["/datasets/d1/progress"]}>
        <Routes>
          <Route path="/datasets/:id/progress" element={<Progress />} />
        </Routes>
      </MemoryRouter>
    </SessionContext.Provider>,
  );
  expect(await screen.findByRole("progressbar", { name: "Pull requests with a label" })).toBeTruthy();
});
