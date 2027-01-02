import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, expect, test, vi } from "vitest";
import { api, type DatasetSummary } from "../api";
import Datasets from "./Datasets";
import { SessionContext } from "../session";
import { serveUnder, testConfig } from "../test-helpers";

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));

afterEach(() => {
  cleanup();
  serveUnder("");
  vi.resetAllMocks();
});

const row = (over: Partial<DatasetSummary>): DatasetSummary => ({
  id: "d1",
  name: "risk",
  role: "rater",
  can_manage: false,
  can_rate: true,
  can_export: false,
  progress: { items: 4, mine: 2, raters: 3, left: 2 },
  ...over,
});

async function show(d: DatasetSummary) {
  vi.mocked(api.get).mockResolvedValue([d]);
  render(
    <MemoryRouter>
      <Datasets />
    </MemoryRouter>,
  );
  await screen.findByText("risk");
}

test("with no datasets, New dataset appears once, in the empty state", async () => {
  vi.mocked(api.get).mockResolvedValue([]);
  render(
    <MemoryRouter>
      <Datasets />
    </MemoryRouter>,
  );
  await screen.findByText("No datasets yet");
  expect(screen.getAllByRole("link", { name: "New dataset" })).toHaveLength(1);
});

test("an admin who is also a rater can label and manage, and export once they've finished", async () => {
  await show(row({ role: "rater", can_manage: true }));
  for (const name of ["Label", "Edit"]) expect(screen.getByRole("link", { name })).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Export" })).toBeNull();
  // Export stays in its place, greyed, and says why: on hover, and when pressed.
  const locked = screen.getByRole("button", { name: "Export" });
  expect(locked.getAttribute("title")).toMatch(/labeled or skipped every/);
  expect(screen.queryByText(/labeled or skipped every/)).toBeNull();
  await userEvent.setup().click(locked);
  expect(screen.getByText(/labeled or skipped every/)).toBeTruthy();
});

test("Export is at the forge's address", async () => {
  serveUnder("/acme");
  await show(row({ role: "owner", can_manage: true, can_export: true }));
  expect(screen.getByRole("link", { name: "Export" }).getAttribute("href")).toBe("/acme/api/datasets/d1/export");
});

test("a manager who rates and has finished can export", async () => {
  await show(row({ role: "owner", can_manage: true, can_export: true, progress: { items: 4, mine: 4, raters: 2, left: 0 } }));
  expect(screen.getByRole("link", { name: "Export" })).toBeTruthy();
  expect(screen.getByRole("link", { name: "Export" }).getAttribute("title")).toBeNull();
});

test("a plain rater only labels", async () => {
  await show(row({ role: "rater", can_manage: false }));
  expect(screen.getByRole("link", { name: "Label" })).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Export" })).toBeNull();
});

test("a non-member admin manages but doesn't label", async () => {
  await show(row({ role: "admin", can_manage: true, can_rate: false, can_export: true }));
  expect(screen.queryByRole("link", { name: "Label" })).toBeNull();
  expect(screen.getByRole("link", { name: "Export" })).toBeTruthy();
});

test("the list shows your progress and how many people have answered", async () => {
  await show(row({}));
  const bar = screen.getByRole("progressbar", { name: "Your progress in risk" });
  expect(bar.getAttribute("aria-valuenow")).toBe("2");
  expect(bar.getAttribute("aria-valuemax")).toBe("4");
  expect(screen.getByText("2 of 4 labeled")).toBeTruthy();
  expect(screen.getByText("answers from 3 people")).toBeTruthy();
  cleanup();
  await show(row({ progress: { items: 4, mine: 0, raters: 0, left: 4 } }));
  expect(screen.getByText("no answers yet")).toBeTruthy();
});

// There's nothing left to label once the rest are skipped.
test("a dataset with only skipped ones left is finished", async () => {
  await show(row({ progress: { items: 4, mine: 3, raters: 1, left: 0 } }));
  expect(screen.queryByRole("link", { name: "Label" })).toBeNull();
  expect(screen.getByRole("link", { name: "Your labels" })).toBeTruthy();
  expect(screen.getByText("3 of 4 labeled, 1 skipped")).toBeTruthy();
  expect(screen.getByText("answers from 1 person")).toBeTruthy();
  expect(screen.getByRole("progressbar").getAttribute("aria-valuenow")).toBe("4");
});

test("a dataset you've finished offers your labels instead of Label", async () => {
  await show(row({ progress: { items: 4, mine: 4, raters: 1, left: 0 } }));
  expect(screen.queryByRole("link", { name: "Label" })).toBeNull();
  expect(screen.getByRole("link", { name: "Your labels" }).getAttribute("href")).toBe("/datasets/d1/mine");
  expect(screen.getByText("All 4 labeled")).toBeTruthy();
});

test("a dataset without merge requests says so, and owners can add some", async () => {
  await show(row({ can_manage: true, progress: { items: 0, mine: 0, raters: 0, left: 0 } }));
  expect(screen.getByText("No merge requests yet")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Add merge requests" }).getAttribute("href")).toBe("/datasets/d1/edit#mrs");
  expect(screen.queryByRole("link", { name: "Label" })).toBeNull();
});

test("an owner who isn't listed as a rater manages but doesn't label", async () => {
  await show(row({ role: "owner", can_manage: true, can_rate: false }));
  expect(screen.queryByRole("link", { name: "Label" })).toBeNull();
  expect(screen.getByRole("link", { name: "Edit" })).toBeTruthy();
});

const github = {
  user: { id: 1, username: "octo", admin: false },
  cfg: testConfig({ forge: "github", forge_url: "https://github.com", api_url: "https://api.github.com" }),
};

test("on GitHub, datasets count pull requests", async () => {
  vi.mocked(api.get).mockResolvedValue([
    row({ role: "admin", can_manage: true, can_rate: false }),
    row({ id: "d2", name: "empty", role: "owner", can_manage: true, progress: { items: 0, mine: 0, raters: 0, left: 0 } }),
  ]);
  render(
    <SessionContext.Provider value={github}>
      <MemoryRouter>
        <Datasets />
      </MemoryRouter>
    </SessionContext.Provider>,
  );
  await screen.findByText("risk");
  expect(screen.getByText("4 pull requests")).toBeTruthy();
  expect(screen.getByText("No pull requests yet")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Add pull requests" })).toBeTruthy();
  expect(document.body.textContent).not.toMatch(/merge request/i);
});
