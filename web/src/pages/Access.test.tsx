import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { listMyGroups, listMyProjects } from "../gitlab";
import { SessionContext } from "../session";
import Access from "./Access";

vi.mock("../gitlab", async (orig) => ({
  ...(await orig<typeof import("../gitlab")>()),
  listMyGroups: vi.fn(),
  listMyProjects: vi.fn(),
}));

beforeEach(() => {
  vi.mocked(listMyGroups).mockResolvedValue([
    { id: 1, full_path: "acme/eng", web_url: "https://gitlab.example.com/groups/acme/eng" },
  ]);
  vi.mocked(listMyProjects).mockResolvedValue([
    { id: 42, path_with_namespace: "acme/api", web_url: "https://gitlab.example.com/acme/api" },
  ]);
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function show(admin = false) {
  render(
    <SessionContext.Provider
      value={{
        user: { id: 1, username: "alice", admin },
        cfg: { forge: "gitlab", forge_url: "https://gitlab.example.com", client_id: "c", token_login: false },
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
  expect((await screen.findByRole("link", { name: "acme/eng" })).getAttribute("href")).toBe(
    "https://gitlab.example.com/groups/acme/eng",
  );
  expect(screen.getByRole("link", { name: "acme/api" })).toBeTruthy();
  expect(screen.queryByText(/instance admin/i)).toBeNull();
});

test("Access says when you're a Pullabel admin", async () => {
  show(true);
  expect(await screen.findByText(/instance admin/i)).toBeTruthy();
});
