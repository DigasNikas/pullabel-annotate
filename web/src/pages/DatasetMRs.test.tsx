import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Navigate, Route, Routes, useParams } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, type Dataset, type ItemRef } from "../api";
import { getProject, getUser, listMembers, getMR, listMergedMRs, listMyGroups, listMyProjects, type MergedMR } from "../forge";
import { SessionContext } from "../session";
import DatasetEdit from "./DatasetEdit";

// Finding MRs and adding them to a dataset, while creating it and while editing it.

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));
vi.mock("../forge", async (orig) => ({
  ...(await orig<typeof import("../forge")>()),
  getProject: vi.fn(),
  getUser: vi.fn(),
  listMyProjects: vi.fn(),
  listMyGroups: vi.fn(),
  listMembers: vi.fn(),
  listMergedMRs: vi.fn(),
  getMR: vi.fn(),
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
  can_export: true,
  hidden: [],
  progress: { items: 3, mine: 0, raters: 0 },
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
    head_sha: "1111111",
    base_sha: "2222222",
    changes_count: null,
  }));
}

let current: Dataset = dataset;

beforeEach(() => {
  current = dataset;
  vi.mocked(api.get).mockImplementation(async (path: string) =>
    path.endsWith("/history") ? [] : path.endsWith("/items") ? { items: [] } : current,
  );
  vi.mocked(getProject).mockImplementation(async (id) => ({ id: Number(id), path_with_namespace: `acme/p${id}`, web_url: "" }));
  vi.mocked(listMyProjects).mockResolvedValue([{ id: 42, path_with_namespace: "acme/p42", web_url: "" }]);
  vi.mocked(listMyGroups).mockResolvedValue([]);
  vi.mocked(listMembers).mockResolvedValue([]);
  vi.mocked(getUser).mockResolvedValue({ id: 1, username: "olivia" });
  vi.mocked(api.send).mockImplementation(async (_m, path, body) =>
    path === "/api/datasets"
      ? { ...dataset, id: "new1" }
      : String(path).endsWith("/items")
        ? { added: (body as { items: ItemRef[] }).items.length, skipped: 0 }
        : undefined,
  );
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function OldAddRoute() {
  const { id } = useParams();
  return <Navigate to={`/datasets/${id}/edit`} replace />;
}

function renderAt(path: string) {
  render(
    <SessionContext.Provider
      value={{
        user: { id: 1, username: "olivia", admin: false },
        cfg: { forge: "gitlab", forge_url: "https://gitlab.example.com", client_id: "c", token_login: false },
      }}
    >
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/datasets/new" element={<DatasetEdit />} />
          <Route path="/datasets/:id/edit" element={<DatasetEdit />} />
          <Route path="/datasets/:id/add" element={<OldAddRoute />} />
          <Route path="/" element={<p>home</p>} />
        </Routes>
      </MemoryRouter>
    </SessionContext.Provider>,
  );
}

const itemCalls = () => vi.mocked(api.send).mock.calls.filter((c) => String(c[1]).endsWith("/items"));

test("creating a dataset can find and add its MRs in one go", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(50));
  renderAt("/datasets/new");
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Name"), "risk");
  await user.click(screen.getByRole("combobox", { name: "Projects" }));
  await user.click(await screen.findByRole("option", { name: "acme/p42" }));
  await user.type(screen.getByLabelText("Label 1"), "low");
  await user.click(screen.getByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/50 merged MRs found/);
  await user.selectOptions(screen.getByLabelText("Sampling"), "random");
  await user.clear(screen.getByLabelText("How many"));
  await user.type(screen.getByLabelText("How many"), "10");
  await user.click(screen.getByRole("button", { name: "Create dataset with 10 MRs" }));
  await screen.findByText("home");
  const [create, add] = vi.mocked(api.send).mock.calls;
  expect(create.slice(0, 2)).toEqual(["POST", "/api/datasets"]);
  expect(add[1]).toBe("/api/datasets/new1/items");
  const body = add[2] as { items: ItemRef[]; search: unknown };
  expect(body.items).toHaveLength(10);
  expect(new Set(body.items.map((i) => i.mr_iid)).size).toBe(10);
  expect(body.items.every((i) => i.sampled_by === "random" && i.project_id === 42 && i.merge_sha === "abcdef1")).toBe(true);
  // The revision raters will read, for the export.
  expect(body.items.every((i) => i.head_sha === "1111111" && i.base_sha === "2222222")).toBe(true);
  expect(JSON.stringify(body)).not.toContain("t0"); // titles never sent to the server
  expect(body.search).toEqual({ project_ids: [42], sampling: "random", requested: 10, found: 50, without_sha: 0 });
});

test("creating a dataset without searching for MRs creates it empty", async () => {
  renderAt("/datasets/new");
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Name"), "risk");
  await user.click(screen.getByRole("combobox", { name: "Projects" }));
  await user.click(await screen.findByRole("option", { name: "acme/p42" }));
  await user.type(screen.getByLabelText("Label 1"), "low");
  await user.click(screen.getByRole("button", { name: "Create dataset" }));
  await screen.findByText("home");
  expect(itemCalls()).toHaveLength(0);
});

test("editing a dataset adds MRs with the search, for its history", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(50));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  expect(await screen.findByText(/3 in this dataset/)).toBeTruthy();
  await user.type(screen.getByLabelText("Merged after"), "2026-01-01");
  await user.click(screen.getByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/50 merged MRs found/);
  // Nothing is sent until Save changes.
  expect(screen.getByText(/Unsaved changes: 50 merge requests to add/)).toBeTruthy();
  expect(itemCalls()).toHaveLength(0);
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText("home");
  expect(listMergedMRs).toHaveBeenCalledWith(42, expect.objectContaining({ mergedAfter: "2026-01-01" }));
  expect(itemCalls()).toHaveLength(1);
  expect((itemCalls()[0][2] as { search: unknown }).search).toEqual({
    project_ids: [42],
    merged_after: "2026-01-01",
    sampling: "all",
    found: 50,
    without_sha: 0,
  });
});

test("adding MRs sends up to 10,000 per request and numbers the parts", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(25000));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/25000 merged MRs found/);
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText("home");
  const bodies = itemCalls().map((c) => c[2] as { items: ItemRef[]; search: { part?: number; parts?: number } });
  expect(bodies.map((b) => b.items.length)).toEqual([10000, 10000, 5000]);
  expect(bodies.map((b) => [b.search.part, b.search.parts])).toEqual([
    [1, 3],
    [2, 3],
    [3, 3],
  ]);
  expect(bodies.flatMap((b) => b.items).every((i) => i.sampled_by === "all")).toBe(true);
});

test("adding MRs only searches the projects left ticked", async () => {
  current = { ...dataset, source_project_ids: [42, 43] };
  vi.mocked(listMergedMRs).mockResolvedValue([]);
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("checkbox", { name: "acme/p43" }));
  await user.click(screen.getByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/No merged MRs found/);
  expect(listMergedMRs).toHaveBeenCalledTimes(1);
  expect(vi.mocked(listMergedMRs).mock.calls[0][0]).toBe(42);
});

test("MRs without a merge or head commit are left out, and the page says so", async () => {
  const list = mrs(4);
  list[1] = { ...list[1], merge_sha: "" };
  list[2] = { ...list[2], head_sha: "" };
  vi.mocked(listMergedMRs).mockResolvedValue(list);
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/2 merged MRs found/);
  expect(screen.getByText(/2 MRs have no commit SHA/)).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText("home");
  const body = itemCalls()[0][2] as { items: ItemRef[]; search: { found: number; without_sha: number } };
  expect(body.items.map((i) => i.mr_iid)).toEqual([1, 4]);
  expect(body.search).toMatchObject({ found: 2, without_sha: 2 });
});

test("Enter in the MR search runs the search and doesn't save the dataset", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(2));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("Target branch"), "main{Enter}");
  await screen.findByText(/2 merged MRs found/);
  expect(listMergedMRs).toHaveBeenCalledWith(42, expect.objectContaining({ targetBranch: "main" }));
  expect(api.send).not.toHaveBeenCalled();
});

test("the MRs section comes right after the projects", async () => {
  renderAt("/datasets/new");
  const headings = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent?.trim());
  expect(headings.indexOf("Merge requests")).toBeLessThan(headings.findIndex((h) => h?.startsWith("Raters")));
});

test("Cancel leaves without saving, while creating and while editing", async () => {
  renderAt("/datasets/new");
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Name"), "risk");
  await user.click(screen.getByRole("link", { name: "Cancel" }));
  await screen.findByText("home");
  cleanup();
  renderAt("/datasets/d1/edit");
  await user.click(await screen.findByRole("link", { name: "Cancel" }));
  await screen.findByText("home");
  expect(api.send).not.toHaveBeenCalled();
});

test("the target branch starts as the projects' default branch", async () => {
  vi.mocked(getProject).mockResolvedValue({ id: 42, path_with_namespace: "acme/p42", web_url: "", default_branch: "trunk" });
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(2));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await waitFor(() => expect((screen.getByLabelText("Target branch") as HTMLInputElement).value).toBe("trunk"));
  expect(screen.getByText(/trunk is the default branch of acme\/p42/)).toBeTruthy();
  await user.clear(screen.getByLabelText("Target branch"));
  expect(screen.getByText(/Searching every branch/)).toBeTruthy();
  await user.type(screen.getByLabelText("Target branch"), "trunk");
  await user.click(screen.getByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/2 merged MRs found/);
  expect(listMergedMRs).toHaveBeenCalledWith(42, expect.objectContaining({ targetBranch: "trunk" }));
});

test("MRs already in the dataset aren't counted as ones to add", async () => {
  vi.mocked(api.get).mockImplementation(async (path: string) =>
    path.endsWith("/history")
      ? []
      : path.endsWith("/items")
        ? {
            items: [
              { project_id: 42, mr_iid: 1 },
              { project_id: 42, mr_iid: 3 },
              { project_id: 7, mr_iid: 2 },
            ],
          }
        : current,
  );
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(4));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/4 merged MRs found/);
  expect(screen.getByText(/Unsaved changes: 2 merge requests to add/)).toBeTruthy();
});

test("finding only MRs already in the dataset leaves nothing to save", async () => {
  vi.mocked(api.get).mockImplementation(async (path: string) =>
    path.endsWith("/history") ? [] : path.endsWith("/items") ? { items: mrs(2).map((m) => ({ project_id: 42, mr_iid: m.iid })) } : current,
  );
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(2));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/2 merged MRs found/);
  expect(screen.queryByText(/merge requests? to add/)).toBeNull();
  expect(screen.getByText(/Everything is saved/)).toBeTruthy();
});

test("MRs can be picked by hand from the ones found", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(4));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/4 merged MRs found/);
  await user.selectOptions(screen.getByLabelText("Sampling"), "manual");
  expect(screen.queryByText(/merge requests? to add/)).toBeNull(); // nothing picked yet
  await user.click(screen.getByRole("checkbox", { name: /!2 t1/ }));
  await user.click(screen.getByRole("checkbox", { name: /!4 t3/ }));
  expect(screen.getByText(/2 merge requests to add/)).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText("home");
  const body = itemCalls()[0][2] as { items: ItemRef[]; search: unknown };
  expect(body.items.map((i) => [i.mr_iid, i.sampled_by])).toEqual([
    [2, "manual"],
    [4, "manual"],
  ]);
  expect(body.search).toEqual({ project_ids: [42], sampling: "manual", found: 4, without_sha: 0 });
});

test("a random sample can't ask for more MRs than were found", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(4));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/4 merged MRs found/);
  await user.selectOptions(screen.getByLabelText("Sampling"), "random");
  const howMany = screen.getByLabelText("How many") as HTMLInputElement;
  expect(howMany.value).toBe("2");
  expect(howMany.max).toBe("4");
  expect(screen.getByText(/2 merge requests to add/)).toBeTruthy();
});

test("the edit page says when the name, projects or raters have unsaved changes", async () => {
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await waitFor(() => expect((screen.getByLabelText("Name") as HTMLInputElement).value).toBe("risk"));
  const state = () => screen.getByText(/Everything is saved|Unsaved changes/);
  await waitFor(() => expect(state().textContent).toMatch(/Everything is saved/));
  await user.type(screen.getByLabelText("Name"), " v2");
  expect(state().textContent).toMatch(/Unsaved changes: the name, projects or raters/);
  await user.clear(screen.getByLabelText("Name"));
  await user.type(screen.getByLabelText("Name"), "risk");
  expect(state().textContent).toMatch(/Everything is saved/);
});

test("the old Add MRs address opens the dataset's edit page", async () => {
  renderAt("/datasets/d1/add");
  expect(await screen.findByRole("button", { name: "Find merged MRs" })).toBeTruthy();
  await waitFor(() => expect(screen.getByRole("heading", { level: 1 }).textContent).toMatch(/Edit risk/));
});

test("saving an edit sends the details first, then labels in their order, then merge requests", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(2));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await waitFor(() => expect((screen.getByLabelText("Name") as HTMLInputElement).value).toBe("risk"));
  await user.type(screen.getByLabelText("Name"), " v2");
  await user.type(screen.getByLabelText("New label"), "high{Enter}");
  await user.click(screen.getByRole("button", { name: "Retire low" }));
  await user.click(screen.getByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/2 merged MRs found/);
  expect(screen.getByText(/Unsaved changes: the name, projects or raters, 2 label changes and 2 merge requests to add/)).toBeTruthy();
  expect(api.send).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText("home");
  expect(vi.mocked(api.send).mock.calls.map((c) => `${c[0]} ${c[1]}`)).toEqual([
    "PATCH /api/datasets/d1",
    "PATCH /api/datasets/d1/keys/low",
    "POST /api/datasets/d1/keys",
    "POST /api/datasets/d1/items",
  ]);
});

test("a label added and removed again before saving sends nothing", async () => {
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("New label"), "high{Enter}");
  await user.click(screen.getByRole("button", { name: "Delete high" }));
  expect(screen.getByText(/Everything is saved/)).toBeTruthy();
});

// Found MRs are narrowed down before sampling, and the history records how.
test("filters narrow the found MRs, and sampling takes from what's left", async () => {
  const bot = { id: 9, username: "dependabot[bot]" };
  const found: MergedMR[] = [
    { ...mrs(1)[0], iid: 1, title: "Retry webhooks", description: "Why" },
    { ...mrs(1)[0], iid: 2, title: "Bump lodash", description: "deps", author: bot },
    { ...mrs(1)[0], iid: 3, title: "Fix login", description: "" },
    { ...mrs(1)[0], iid: 4, title: "Revert retry", description: "Broke prod" },
  ];
  vi.mocked(listMergedMRs).mockResolvedValue(found);
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/4 merged MRs found/);
  expect(screen.getByText("4 of 4 match.")).toBeTruthy();
  await user.type(screen.getByLabelText("Title"), "revert");
  expect(screen.getByText("3 of 4 match.")).toBeTruthy();
  await user.click(screen.getByRole("checkbox", { name: /dependabot\[bot\] \(1\)/ }));
  await user.click(screen.getByRole("checkbox", { name: /Has a description/ }));
  expect(screen.getByText("1 of 4 match.")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await screen.findByText("home");
  const call = vi.mocked(api.send).mock.calls.find((c) => String(c[1]).endsWith("/items"))!;
  const body = call[2] as { items: ItemRef[]; search: Record<string, unknown> };
  expect(body.items.map((i) => i.mr_iid)).toEqual([1]);
  expect(body.search.found).toBe(4);
  expect(body.search.filters).toEqual({ title: "exclude", authors_left_out: 1, description: true, matched: 1 });
  expect(JSON.stringify(body)).not.toContain("revert");
});

// Counts the search didn't bring are read once, MR by MR, and only when a
// filter needs them.
test("the comments filter reads counts the search didn't bring, once", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue(mrs(3));
  vi.mocked(getMR).mockImplementation(async (_p, iid) => ({ ...mrs(3)[iid - 1], comments: iid - 1, changes_count: String(iid * 10) }));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Find merged MRs" }));
  await screen.findByText(/3 merged MRs found/);
  expect(getMR).not.toHaveBeenCalled();
  await user.click(screen.getByRole("checkbox", { name: "Has comments" }));
  expect(await screen.findByText("2 of 3 match.")).toBeTruthy();
  expect(getMR).toHaveBeenCalledTimes(3);
  await user.type(screen.getByLabelText("Most files"), "20");
  expect(await screen.findByText("1 of 3 match.")).toBeTruthy();
  await user.click(screen.getByRole("checkbox", { name: "Has comments" }));
  await user.click(screen.getByRole("checkbox", { name: "Has comments" }));
  expect(getMR).toHaveBeenCalledTimes(3);
});
