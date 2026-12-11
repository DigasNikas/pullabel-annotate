import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, type Dataset } from "../api";
import { getProject, getUser, listMyGroups, listMyProjects } from "../forge";
import Access from "../pages/Access";
import DatasetEdit from "../pages/DatasetEdit";
import Mine from "../pages/Mine";
import Progress from "../pages/Progress";
import { SessionContext } from "../session";

// Every page below the datasets list has a back link above its title.

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));
vi.mock("../forge", async (orig) => ({
  ...(await orig<typeof import("../forge")>()),
  getProject: vi.fn(),
  getUser: vi.fn(),
  getMR: vi.fn(),
  listMyGroups: vi.fn(),
  listMyProjects: vi.fn(),
  listMembers: vi.fn(),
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
  can_rate: true,
  can_export: false,
  hidden: [],
  progress: { items: 0, mine: 0, raters: 0 },
};

beforeEach(() => {
  vi.mocked(api.get).mockImplementation(async (path: string) => {
    if (path.endsWith("/history")) return [];
    if (path.endsWith("/mine")) return [];
    if (path.endsWith("/progress")) return { items: 0, raters: [], mrs: [] };
    return dataset;
  });
  vi.mocked(getProject).mockResolvedValue({ id: 42, path_with_namespace: "acme/api", web_url: "" });
  vi.mocked(getUser).mockResolvedValue({ id: 1, username: "olivia" });
  vi.mocked(listMyGroups).mockResolvedValue([]);
  vi.mocked(listMyProjects).mockResolvedValue([]);
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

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
          <Route path="/access" element={<Access />} />
          <Route path="/datasets/new" element={<DatasetEdit />} />
          <Route path="/datasets/:id/edit" element={<DatasetEdit />} />
          <Route path="/datasets/:id/mine" element={<Mine />} />
          <Route path="/datasets/:id/progress" element={<Progress />} />
        </Routes>
      </MemoryRouter>
    </SessionContext.Provider>,
  );
}

for (const [path, name, href] of [
  ["/access", "← Datasets", "/"],
  ["/datasets/new", "← Datasets", "/"],
  ["/datasets/d1/edit", "← Datasets", "/"],
  ["/datasets/d1/progress", "← Datasets", "/"],
  ["/datasets/d1/mine", "← Labeling", "/datasets/d1/label"],
] as const) {
  test(`${path} has a back link`, async () => {
    renderAt(path);
    const link = await screen.findByRole("link", { name });
    expect(link.getAttribute("href")).toBe(href);
    expect(link.className).toContain("back");
  });
}
