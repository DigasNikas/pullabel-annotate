import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, ApiError, type Dataset } from "../api";
import { dayText } from "../dates";
import { getProject, getUser, ForgeError, listMembers, listMyGroups, listMyProjects } from "../forge";
import { SessionContext } from "../session";
import { serveUnder, testConfig } from "../test-helpers";
import DatasetEdit from "./DatasetEdit";

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));
vi.mock("../forge", async (orig) => ({
  ...(await orig<typeof import("../forge")>()),
  getProject: vi.fn(),
  listMyProjects: vi.fn(),
  listMyGroups: vi.fn(),
  listMembers: vi.fn(),
  getUser: vi.fn(),
}));

beforeEach(() => {
  vi.mocked(listMyProjects).mockImplementation(async (q) =>
    [
      { id: 42, path_with_namespace: "acme/api", web_url: "" },
      { id: 43, path_with_namespace: "acme/web", web_url: "" },
    ].filter((p) => p.path_with_namespace.includes(q)),
  );
  vi.mocked(listMyGroups).mockResolvedValue([{ id: 7, full_path: "acme/platform", web_url: "" }]);
  vi.mocked(listMembers).mockImplementation(async (source) =>
    source.kind === "project"
      ? [
          { id: 200, username: "uma", name: "Uma" },
          { id: 201, username: "bo", name: "Bo" },
        ]
      : [{ id: 200, username: "uma", name: "Uma" }],
  );
  vi.mocked(getProject).mockImplementation(async (p) => {
    if (p === 42) return { id: 42, path_with_namespace: "acme/api", web_url: "" };
    throw new ForgeError(404);
  });
  vi.mocked(getUser).mockResolvedValue({ id: 200, username: "uma", name: "Uma Reis" });
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function renderAt(path: string, forge: "gitlab" | "github" = "gitlab") {
  render(
    <SessionContext.Provider
      value={{
        user: { id: 1, username: "olivia", admin: false },
        cfg: testConfig({ forge, forge_url: forge === "github" ? "https://github.com" : "https://gitlab.example.com" }),
      }}
    >
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/datasets/new" element={<DatasetEdit />} />
          <Route path="/datasets/:id/edit" element={<DatasetEdit />} />
          <Route path="/" element={<p>home</p>} />
        </Routes>
      </MemoryRouter>
    </SessionContext.Provider>,
  );
}

async function pick(user: ReturnType<typeof userEvent.setup>, field: string, type: string, option: string | RegExp) {
  await user.click(screen.getByRole("combobox", { name: field }));
  if (type) await user.type(screen.getByRole("combobox", { name: field }), type);
  await user.click(await screen.findByRole("option", { name: option }));
}

test("DatasetEdit picks projects, groups and users from lists and sends IDs", async () => {
  vi.mocked(api.send).mockResolvedValue({ id: "d1" });
  renderAt("/datasets/new");
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Name"), "risk");
  expect(screen.queryByLabelText(/Raters per MR/)).toBeNull();
  await pick(user, "Projects", "", "acme/api");
  // Raters: one "+ Add" for groups and people.
  await user.click(screen.getByRole("button", { name: "+ Add a group or person" }));
  await pick(user, "Add a group or person", "", /^acme\/platform/);
  await pick(user, "Add a group or person", "", /^@bo/);
  await user.type(screen.getByLabelText("Label 1"), "low{Enter}high");
  await user.click(screen.getByRole("button", { name: "Create dataset" }));
  await waitFor(() => expect(api.send).toHaveBeenCalled());
  const [method, path, body] = vi.mocked(api.send).mock.calls[0];
  expect(method).toBe("POST");
  expect(path).toBe("/api/datasets");
  expect(body).toEqual({
    name: "risk",
    source_project_ids: [42],
    keys: ["low", "high"],
    members: [
      { kind: "group", ref: "acme/platform" },
      { kind: "user", ref: "201" },
    ],
    hidden: [],
  });
  await screen.findByText("home");
});

test("DatasetEdit keeps what raters see under Advanced, closed, and sends what's unticked", async () => {
  vi.mocked(api.send).mockResolvedValue({ id: "d1" });
  renderAt("/datasets/new");
  const user = userEvent.setup();
  const advanced = screen.getByText("Advanced").closest("details")!;
  expect(advanced.open).toBe(false);
  expect(advanced.textContent).toMatch(/Raters see everything/);
  await user.click(screen.getByText("Advanced"));
  await user.click(screen.getByRole("checkbox", { name: /Discussions/ }));
  await user.click(screen.getByRole("checkbox", { name: /Links to GitLab/ }));
  expect(advanced.textContent).toMatch(/Hidden from raters: discussions, links to GitLab/);
  await user.type(screen.getByLabelText("Name"), "risk");
  await pick(user, "Projects", "", "acme/api");
  await user.type(screen.getByLabelText("Label 1"), "low");
  await user.click(screen.getByRole("button", { name: "Create dataset" }));
  await waitFor(() => expect(api.send).toHaveBeenCalled());
  expect(vi.mocked(api.send).mock.calls[0][2]).toMatchObject({ hidden: ["discussions", "forge_links"] });
});

test("DatasetEdit keeps at least one part for raters to see", async () => {
  renderAt("/datasets/new");
  const user = userEvent.setup();
  await user.click(screen.getByText("Advanced"));
  for (const name of [/Title/, /Author/, /Description/, /Changes/, /Commits/, /Discussions/]) {
    await user.click(screen.getByRole("checkbox", { name }));
  }
  const last = screen.getByRole("checkbox", { name: /Links to GitLab/ }) as HTMLInputElement;
  expect(last.checked).toBe(true);
  expect(last.disabled).toBe(true);
});

test("DatasetEdit opens Advanced when the dataset hides something, and saves a change to it", async () => {
  const d: Dataset = {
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
    hidden: ["title"],
    progress: { items: 0, mine: 0, raters: 0, left: 0 },
  };
  vi.mocked(api.get).mockResolvedValue(d);
  vi.mocked(api.send).mockResolvedValue(d);
  renderAt("/datasets/d1/edit");
  const title = (await screen.findByRole("checkbox", { name: /Title/ })) as HTMLInputElement;
  expect(screen.getByText("Advanced").closest("details")!.open).toBe(true);
  expect(title.checked).toBe(false);
  expect(screen.getByText("Everything is saved.")).toBeTruthy();
  const user = userEvent.setup();
  await user.click(title);
  expect(screen.getByText(/Unsaved changes: what raters see/)).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(api.send).toHaveBeenCalled());
  const [method, , body] = vi.mocked(api.send).mock.calls[0];
  expect(method).toBe("PATCH");
  expect(body).toMatchObject({ hidden: [] });
});

test("DatasetEdit needs at least one project", async () => {
  renderAt("/datasets/new");
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Name"), "risk");
  await user.type(screen.getByLabelText("Label 1"), "low");
  await user.click(screen.getByRole("button", { name: "Create dataset" }));
  expect(await screen.findByText(/Pick at least one project/)).toBeTruthy();
  expect(api.send).not.toHaveBeenCalled();
});

test("DatasetEdit edit mode shows picked projects and people and patches without keys", async () => {
  const d: Dataset = {
    id: "d1",
    name: "risk",
    source_project_ids: [42],
    owner_id: 1,
    keys: [{ key: "low", retired: false }],
    members: [{ kind: "user", ref: "200" }],
    role: "owner",
    can_manage: true,
    can_rate: false,
    can_export: true,
    hidden: [],
    progress: { items: 0, mine: 0, raters: 0, left: 0 },
  };
  vi.mocked(api.get).mockResolvedValue(d);
  vi.mocked(api.send).mockResolvedValue(d);
  renderAt("/datasets/d1/edit");
  expect(await screen.findByRole("button", { name: "Remove acme/api" })).toBeTruthy();
  // Named as when they were picked.
  expect((await screen.findByRole("listitem", { name: "@uma" })).textContent).toContain("@uma Uma Reis");
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Name"), " v2");
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(api.send).toHaveBeenCalled());
  const [method, path, body] = vi.mocked(api.send).mock.calls[0];
  expect(method).toBe("PATCH");
  expect(path).toBe("/api/datasets/d1");
  expect(body).not.toHaveProperty("keys");
  expect(body).toMatchObject({ source_project_ids: [42], members: [{ kind: "user", ref: "200" }] });
});

test("DatasetEdit needs at least one label, all different", async () => {
  renderAt("/datasets/new");
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Name"), "risk");
  await pick(user, "Projects", "", "acme/api");
  await user.click(screen.getByRole("button", { name: "Create dataset" }));
  expect(await screen.findByText(/Add at least one label/)).toBeTruthy();
  await user.type(screen.getByLabelText("Label 1"), "low{Enter}low");
  await user.click(screen.getByRole("button", { name: "Create dataset" }));
  expect(await screen.findByText(/Labels must all be different/)).toBeTruthy();
  expect(api.send).not.toHaveBeenCalled();
});

test("DatasetEdit edit mode adds a label with Enter, retires one and deletes one", async () => {
  const d: Dataset = {
    id: "d1",
    name: "risk",
    source_project_ids: [42],
    owner_id: 1,
    keys: [
      { key: "low", retired: false },
      { key: "high/?&", retired: false },
    ],
    members: [],
    role: "owner",
    can_manage: true,
    can_rate: false,
    can_export: true,
    hidden: [],
    progress: { items: 0, mine: 0, raters: 0, left: 0 },
  };
  vi.mocked(api.get).mockResolvedValue(d);
  vi.mocked(api.send).mockResolvedValue(undefined);
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("New label"), "medium{Enter}");
  await user.click(screen.getByRole("button", { name: "Retire low" }));
  await user.click(screen.getByRole("button", { name: "Delete high/?&" }));
  expect(api.send).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("POST", "/api/datasets/d1/keys", { key: "medium" }));
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("PATCH", "/api/datasets/d1/keys?key=low", { retired: true }));
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("DELETE", "/api/datasets/d1/keys?key=high%2F%3F%26"));
});

test("DatasetEdit shows the dataset's history in plain sentences", async () => {
  const d: Dataset = {
    id: "d1",
    name: "risk v2",
    source_project_ids: [42],
    owner_id: 1,
    keys: [{ key: "low", retired: false }],
    members: [],
    role: "owner",
    can_manage: true,
    can_rate: false,
    can_export: true,
    hidden: [],
    progress: { items: 0, mine: 0, raters: 0, left: 0 },
  };
  const by = { id: 1, username: "olivia" };
  const history = [
    {
      at: "2026-12-07T10:05:00Z",
      by,
      kind: "mrs_added",
      detail: {
        project_ids: [42],
        merged_after: "2026-01-01",
        merged_before: "2026-04-01",
        target_branch_filter: true,
        filters: { title: "exclude", authors_left_out: 1, description: true, min_comments: 2, min_files: 1, max_files: 30, matched: 300 },
        sampling: "random",
        requested: 240,
        found: 1180,
        added: 238,
        already_in_dataset: 2,
      },
    },
    { at: "2026-12-07T10:04:00Z", by, kind: "label_retired", detail: { key: "unsure" } },
    { at: "2026-12-07T10:04:30Z", by, kind: "view_changed", detail: { hidden: ["title", "forge_links"] } },
    { at: "2026-12-07T10:04:20Z", by, kind: "view_changed", detail: { hidden: [] } },
    {
      at: "2026-12-07T10:03:00Z",
      by,
      kind: "raters_changed",
      detail: { added: [{ kind: "user", ref: "200" }], removed: [{ kind: "group", ref: "acme/old" }] },
    },
    { at: "2026-12-07T10:02:00Z", by, kind: "renamed", detail: { from: "risk", to: "risk v2" } },
    { at: "2026-12-07T10:01:00Z", by, kind: "created", detail: { name: "risk", labels: ["low", "unsure"], project_ids: [42], raters: [] } },
  ];
  vi.mocked(api.get).mockImplementation(async (path: string) => (path.endsWith("/history") ? history : d));
  renderAt("/datasets/d1/edit");
  const section = await screen.findByRole("region", { name: "History" });
  await waitFor(() => expect(section.textContent).toMatch(/Added 238 MRs \(2 were already in the dataset\)/));
  // Project and user names come from the forge after the history itself.
  await waitFor(() => expect(section.textContent).toMatch(/from acme\/api/));
  await waitFor(() => expect(section.textContent).toMatch(/Added @uma as a rater/));
  // Both days were searched; the record's second date is the day after.
  expect(section.textContent).toContain(`merged from ${dayText("2026-01-01")} to ${dayText("2026-03-31")}`);
  expect(section.textContent).toMatch(/one target branch/);
  expect(section.textContent).toMatch(
    /narrowed to 300: titles filtered out by words, 1 author left out, with a description, at least 2 comments, 1 to 30 files changed/,
  );
  expect(section.textContent).toMatch(/random sample of 240 out of 1180 found/);
  expect(section.textContent).toMatch(/Retired the label unsure/);
  expect(section.textContent).toMatch(/Hid from raters: title, links to GitLab/);
  expect(section.textContent).toMatch(/Showed raters everything/);
  expect(section.textContent).toMatch(/Added @uma as a rater/);
  expect(section.textContent).toMatch(/Removed acme\/old/);
  expect(section.textContent).toMatch(/Renamed it from risk to risk v2/);
  expect(section.textContent).toMatch(/Created the dataset with the labels low and unsure/);
  expect(section.textContent).toMatch(/olivia/);
});

test("DatasetEdit deletes a dataset once its name is typed back", async () => {
  const d: Dataset = {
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
    progress: { items: 12, mine: 0, raters: 0, left: 12 },
  };
  vi.mocked(api.get).mockResolvedValue(d);
  vi.mocked(api.send).mockResolvedValue(undefined);
  serveUnder("/acme");
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Delete dataset…" }));
  expect(screen.getByText(/12 MRs and every answer/)).toBeTruthy();
  expect(screen.getByRole("link", { name: "Export the labels" }).getAttribute("href")).toBe("/acme/api/datasets/d1/export");
  const confirm = screen.getByRole("button", { name: "Delete risk for good" }) as HTMLButtonElement;
  const field = screen.getByLabelText(/Type risk to confirm/);
  expect(document.activeElement).toBe(field);
  await user.type(field, "Risk");
  expect(confirm.disabled).toBe(true);
  await user.clear(field);
  await user.type(field, "risk");
  expect(confirm.disabled).toBe(false);
  await user.click(confirm);
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("DELETE", "/api/datasets/d1", { name: "risk" }));
  await screen.findByText("home");
});

test("on GitHub, a new dataset speaks of pull requests", async () => {
  renderAt("/datasets/new", "github");
  await screen.findByText("Raters pick one per pull request. The order sets their keyboard shortcuts.");
  expect(document.body.textContent).not.toMatch(/merge request/i);
});

test("on GitHub, the history and the delete warning count PRs", async () => {
  const d: Dataset = {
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
    progress: { items: 12, mine: 0, raters: 0, left: 12 },
  };
  const history = [
    { at: "2026-12-07T10:05:00Z", by: { id: 1, username: "olivia" }, kind: "mrs_added", detail: { added: 3, already_in_dataset: 1 } },
  ];
  vi.mocked(api.get).mockImplementation(async (path: string) => (path.endsWith("/history") ? history : d));
  renderAt("/datasets/d1/edit", "github");
  const section = await screen.findByRole("region", { name: "History" });
  await waitFor(() => expect(section.textContent).toMatch(/Added 3 PRs \(1 was already in the dataset\)/));
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Delete dataset…" }));
  expect(screen.getByText(/12 PRs and every answer/)).toBeTruthy();
  expect(document.body.textContent).not.toMatch(/merge request|\bMRs?\b/i);
});

// Only the server knows which labels are in use, and says so on Save.
test("DatasetEdit keeps a label the server won't delete, and stops offering to", async () => {
  const d: Dataset = {
    id: "d1",
    name: "risk",
    source_project_ids: [42],
    owner_id: 1,
    keys: [
      { key: "low", retired: false },
      { key: "high", retired: false },
    ],
    members: [],
    role: "owner",
    can_manage: true,
    can_rate: false,
    can_export: true,
    hidden: [],
    progress: { items: 2, mine: 0, raters: 1, left: 2 },
  };
  vi.mocked(api.get).mockResolvedValue(d);
  vi.mocked(api.send).mockRejectedValueOnce(new ApiError(409, "conflict"));
  renderAt("/datasets/d1/edit");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Delete high" }));
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  expect(await screen.findByText("high has been used in answers, so it can't be deleted. Retire it instead.")).toBeTruthy();
  expect(screen.queryByText("will be deleted")).toBeNull();
  expect(screen.getByText("Everything is saved.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Delete high" })).toBeNull();
  expect(screen.getByRole("button", { name: "Delete low" })).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Retire high" }));
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(api.send).toHaveBeenLastCalledWith("PATCH", "/api/datasets/d1/keys?key=high", { retired: true }));
});
