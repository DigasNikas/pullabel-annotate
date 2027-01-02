import { cleanup, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { listMyGroups, listMyProjects } from "../forge";
import type { Config } from "../config";
import { SessionContext } from "../session";
import { testConfig } from "../test-helpers";
import Access from "./Access";

vi.mock("../forge", async (orig) => ({
  ...(await orig<typeof import("../forge")>()),
  listMyGroups: vi.fn(),
  listMyProjects: vi.fn(),
}));

beforeEach(() => {
  vi.mocked(listMyGroups).mockResolvedValue([{ id: 1, full_path: "acme/eng", web_url: "https://gitlab.example.com/groups/acme/eng" }]);
  vi.mocked(listMyProjects).mockResolvedValue([
    { id: 42, path_with_namespace: "acme/api", web_url: "https://gitlab.example.com/acme/api" },
  ]);
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function show(admin = false, forge: Partial<Config> = {}) {
  render(
    <SessionContext.Provider
      value={{
        user: { id: 1, username: "alice", admin },
        cfg: testConfig(forge),
      }}
    >
      <MemoryRouter>
        <Access />
      </MemoryRouter>
    </SessionContext.Provider>,
  );
}

test("Access shows the forge, the account, its groups and projects", async () => {
  show();
  expect(screen.getByText(/gitlab\.example\.com/)).toBeTruthy();
  expect(screen.getByRole("link", { name: "@alice" }).getAttribute("href")).toBe("https://gitlab.example.com/alice");
  expect((await screen.findByRole("link", { name: "acme/eng" })).getAttribute("href")).toBe("https://gitlab.example.com/groups/acme/eng");
  expect(screen.getByRole("link", { name: "acme/api" })).toBeTruthy();
  expect(screen.queryByText(/admin/i)).toBeNull();
});

// Admins are a forge's: the others on the same server are none of their business.
test("Access says when you're an admin, and of what", async () => {
  show(true, { name: "Acme GitLab" });
  expect(await screen.findByText("You're an admin here: you can see and manage every dataset on Acme GitLab.")).toBeTruthy();
});

test("Access says when there may be more than it lists", async () => {
  const projects = (n: number) =>
    vi
      .mocked(listMyProjects)
      .mockResolvedValue(
        Array.from({ length: n }, (_, i) => ({ id: i + 1, path_with_namespace: `acme/p${i + 1}`, web_url: "https://x.example" })),
      );
  projects(100);
  show();
  expect(await screen.findByText("Showing the first 100.")).toBeTruthy();
  cleanup();
  projects(130); // GitHub's are read to the end
  show();
  await screen.findByRole("link", { name: "acme/p130" });
  expect(screen.queryByText(/Showing the first/)).toBeNull();
});

// Only GitLab's groups have subgroups, whose members a group's are.
test.each([
  ["gitlab", "Groups", "Datasets that list one of these groups (or a parent or subgroup of it) include you as a rater."],
  ["github", "Organizations and teams", "Datasets that list one of these organizations or teams include you as a rater."],
  ["gitea", "Organizations and teams", "Datasets that list one of these organizations or teams include you as a rater."],
  ["forgejo", "Organizations and teams", "Datasets that list one of these organizations or teams include you as a rater."],
] as const)("Access calls groups what %s does", async (forge, title, text) => {
  show(false, { forge });
  await screen.findByRole("link", { name: "acme/eng" });
  const section = screen.getByRole("heading", { name: title }).closest("section") as HTMLElement;
  expect(within(section).getByText(text)).toBeTruthy();
});
