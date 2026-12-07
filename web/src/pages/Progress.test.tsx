import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, type Dataset, type ProgressReport } from "../api";
import { getMR, getUser, listMembers, type MergedMR } from "../gitlab";
import Progress from "./Progress";

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));
vi.mock("../gitlab", async (orig) => ({
  ...(await orig<typeof import("../gitlab")>()),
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
  progress: { items: 3, mine: 0, raters: 2 },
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
  changes_count: "3",
});

beforeEach(() => {
  vi.mocked(api.get).mockImplementation(async (path: string) => (path.endsWith("/progress") ? report : dataset));
  vi.mocked(listMembers).mockResolvedValue([
    { id: 200, username: "uma", name: "Uma" },
    { id: 201, username: "bo", name: "Bo" },
  ]);
  vi.mocked(getUser).mockImplementation(async (id) => ({ id, username: id === 31 ? "priya" : "old.timer" }));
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

test("Progress points at the MRs that need attention", async () => {
  show();
  expect(await screen.findByText(/1 of 3 MRs has no labels yet/)).toBeTruthy();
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
