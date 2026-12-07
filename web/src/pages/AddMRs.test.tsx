import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, type Dataset, type ItemRef } from "../api";
import { getProject, listMergedMRs, type MergedMR } from "../gitlab";
import AddMRs from "./AddMRs";

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));
vi.mock("../gitlab", async (orig) => ({
  ...(await orig<typeof import("../gitlab")>()),
  getProject: vi.fn(),
  listMergedMRs: vi.fn(),
}));

const dataset: Dataset = {
  id: "d1",
  name: "risk",
  source_project_ids: [42],
  owner_id: 1,
  keys: [{ key: "low", retired: false }],
  members: [],
  role: "owner",
  can_manage: true,
  can_rate: false,
  progress: { items: 0, mine: 0, raters: 0 },
};

function mrs(n: number): MergedMR[] {
  return Array.from({ length: n }, (_, i) => ({
    project_id: 42,
    iid: i + 1,
    title: `t${i}`,
    author: { id: 7, username: "a" },
    merged_at: "2026-06-01T00:00:00Z",
    web_url: "",
    merge_sha: "abcdef1",
    changes_count: null,
  }));
}

beforeEach(() => {
  vi.mocked(api.get).mockResolvedValue(dataset);
  vi.mocked(getProject).mockResolvedValue({ id: 42, path_with_namespace: "acme/api", web_url: "" });
  vi.mocked(api.send).mockImplementation(async (_m, _p, body) => ({
    added: (body as { items: ItemRef[] }).items.length,
    skipped: 0,
  }));
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function renderPage() {
  render(
    <MemoryRouter initialEntries={["/datasets/d1/add"]}>
      <Routes>
        <Route path="/datasets/:id/add" element={<AddMRs />} />
      </Routes>
    </MemoryRouter>,
  );
}

test("AddMRs random sampling posts n items with sampled_by random", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(50));
  renderPage();
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("Merged after"), "2026-01-01");
  await user.click(screen.getByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/50 merged MRs found/);
  await user.selectOptions(screen.getByLabelText("Sampling"), "random");
  await user.clear(screen.getByLabelText("How many"));
  await user.type(screen.getByLabelText("How many"), "10");
  await user.click(screen.getByRole("button", { name: /Add 10 MRs/ }));
  await screen.findByText(/Added 10/);
  expect(listMergedMRs).toHaveBeenCalledWith(42, expect.objectContaining({ mergedAfter: "2026-01-01" }));
  expect(api.send).toHaveBeenCalledTimes(1);
  const [method, path, body] = vi.mocked(api.send).mock.calls[0];
  expect(method).toBe("POST");
  expect(path).toBe("/api/datasets/d1/items");
  const items = (body as { items: ItemRef[] }).items;
  expect(items).toHaveLength(10);
  expect(new Set(items.map((i) => i.mr_iid)).size).toBe(10);
  expect(items.every((i) => i.sampled_by === "random" && i.project_id === 42 && i.merge_sha === "abcdef1")).toBe(true);
  expect(JSON.stringify(body)).not.toContain("t0"); // titles never sent to the server
  // How the MRs were found goes along, for the dataset's history.
  expect((body as { search: unknown }).search).toEqual({
    project_ids: [42],
    merged_after: "2026-01-01",
    sampling: "random",
    requested: 10,
    found: 50,
    without_sha: 0,
  });
});

test("AddMRs sends up to 10,000 MRs per request and numbers the parts", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(25000));
  renderPage();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/25000 merged MRs found/);
  await user.click(screen.getByRole("button", { name: /Add 25000 MRs/ }));
  await screen.findByText(/Added 25000/);
  const bodies = vi.mocked(api.send).mock.calls.map((c) => c[2] as { items: ItemRef[]; search: { part?: number; parts?: number } });
  expect(bodies.map((b) => b.items.length)).toEqual([10000, 10000, 5000]);
  expect(bodies.map((b) => [b.search.part, b.search.parts])).toEqual([
    [1, 3],
    [2, 3],
    [3, 3],
  ]);
  const all = vi.mocked(api.send).mock.calls.flatMap((c) => (c[2] as { items: ItemRef[] }).items);
  expect(all.every((i) => i.sampled_by === "all")).toBe(true);
});

test("AddMRs only queries the selected projects", async () => {
  vi.mocked(api.get).mockResolvedValue({ ...dataset, source_project_ids: [42, 43] });
  vi.mocked(getProject).mockImplementation(async (id) => ({ id: Number(id), path_with_namespace: `acme/p${id}`, web_url: "" }));
  vi.mocked(listMergedMRs).mockResolvedValue([]);
  renderPage();
  const user = userEvent.setup();
  await user.click(await screen.findByLabelText("acme/p43"));
  await user.click(screen.getByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/0 merged MRs found/);
  expect(listMergedMRs).toHaveBeenCalledTimes(1);
  expect(vi.mocked(listMergedMRs).mock.calls[0][0]).toBe(42);
});

test("AddMRs leaves out MRs without a commit SHA and says so", async () => {
  const list = mrs(3);
  list[1] = { ...list[1], merge_sha: "" };
  vi.mocked(listMergedMRs).mockResolvedValue(list);
  renderPage();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/2 merged MRs found/);
  expect(screen.getByText(/1 MR has no commit SHA/)).toBeTruthy();
  await user.click(screen.getByRole("button", { name: /Add 2 MRs/ }));
  await screen.findByText(/Added 2/);
  const body = vi.mocked(api.send).mock.calls[0][2] as { items: ItemRef[] };
  expect(body.items.map((i) => i.mr_iid)).toEqual([1, 3]);
});
