import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, type Dataset } from "../api";
import { getProject, getUser, GitLabError, listMembers, listMyGroups, listMyProjects } from "../gitlab";
import DatasetEdit from "./DatasetEdit";

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));
vi.mock("../gitlab", async (orig) => ({
  ...(await orig<typeof import("../gitlab")>()),
  getProject: vi.fn(),
  listMyProjects: vi.fn(),
  listMyGroups: vi.fn(),
  listMembers: vi.fn(),
  getUser: vi.fn(),
}));

beforeEach(() => {
  vi.mocked(listMyProjects).mockImplementation(async (q) =>
    [{ id: 42, path_with_namespace: "acme/api", web_url: "" }, { id: 43, path_with_namespace: "acme/web", web_url: "" }].filter((p) =>
      p.path_with_namespace.includes(q),
    ),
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
    throw new GitLabError(404);
  });
  vi.mocked(getUser).mockResolvedValue({ id: 200, username: "uma" });
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function renderAt(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/datasets/new" element={<DatasetEdit />} />
        <Route path="/datasets/:id/edit" element={<DatasetEdit />} />
        <Route path="/" element={<p>home</p>} />
      </Routes>
    </MemoryRouter>,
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
  await pick(user, "Groups", "", "acme/platform");
  // People come from the picked project's and group's members, without typing.
  await user.click(screen.getByRole("combobox", { name: "People" }));
  expect(await screen.findByRole("option", { name: /^@bo/ })).toBeTruthy();
  expect(screen.getAllByRole("option", { name: /^@uma/ })).toHaveLength(1);
  await user.click(screen.getByRole("option", { name: /^@uma/ }));
  await user.type(screen.getByLabelText("Label keys (one per line)"), "low{enter}high");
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
      { kind: "user", ref: "200" },
    ],
  });
  await screen.findByText("home");
});

test("DatasetEdit needs at least one project", async () => {
  renderAt("/datasets/new");
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Name"), "risk");
  await user.type(screen.getByLabelText("Label keys (one per line)"), "low");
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
    progress: { items: 0, mine: 0, raters: 0 },
  };
  vi.mocked(api.get).mockResolvedValue(d);
  vi.mocked(api.send).mockResolvedValue(d);
  renderAt("/datasets/d1/edit");
  expect(await screen.findByRole("button", { name: "Remove acme/api" })).toBeTruthy();
  expect(await screen.findByRole("button", { name: "Remove @uma" })).toBeTruthy();
  await userEvent.setup().click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(api.send).toHaveBeenCalled());
  const [method, path, body] = vi.mocked(api.send).mock.calls[0];
  expect(method).toBe("PATCH");
  expect(path).toBe("/api/datasets/d1");
  expect(body).not.toHaveProperty("keys");
  expect(body).toMatchObject({ source_project_ids: [42], members: [{ kind: "user", ref: "200" }] });
});

test("DatasetEdit label-keys placeholder is one line", async () => {
  renderAt("/datasets/new");
  const box = await screen.findByLabelText(/Label keys/);
  expect(box.getAttribute("placeholder")).not.toContain("\n");
});

test("DatasetEdit asks for a project or group before listing people", async () => {
  renderAt("/datasets/new");
  await userEvent.setup().click(screen.getByRole("combobox", { name: "People" }));
  expect(await screen.findByText(/Pick a project or group first/)).toBeTruthy();
  expect(listMembers).not.toHaveBeenCalled();
});
