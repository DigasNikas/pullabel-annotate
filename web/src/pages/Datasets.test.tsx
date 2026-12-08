import { cleanup, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, expect, test, vi } from "vitest";
import { api, type DatasetSummary } from "../api";
import Datasets from "./Datasets";

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const row = (over: Partial<DatasetSummary>): DatasetSummary => ({
  id: "d1",
  name: "risk",
  role: "rater",
  can_manage: false,
  can_rate: true,
  progress: { items: 4, mine: 2, raters: 3 },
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

test("an admin who is also a rater can label and manage", async () => {
  await show(row({ role: "rater", can_manage: true }));
  for (const name of ["Label", "Edit", "Export"]) expect(screen.getByRole("link", { name })).toBeTruthy();
});

test("a plain rater only labels", async () => {
  await show(row({ role: "rater", can_manage: false }));
  expect(screen.getByRole("link", { name: "Label" })).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Export" })).toBeNull();
});

test("a non-member admin manages but doesn't label", async () => {
  await show(row({ role: "admin", can_manage: true, can_rate: false }));
  expect(screen.queryByRole("link", { name: "Label" })).toBeNull();
  expect(screen.getByRole("link", { name: "Export" })).toBeTruthy();
});

test("the list shows your progress and how many people have started", async () => {
  await show(row({}));
  const bar = screen.getByRole("progressbar", { name: "Your progress in risk" });
  expect(bar.getAttribute("aria-valuenow")).toBe("2");
  expect(bar.getAttribute("aria-valuemax")).toBe("4");
  expect(screen.getByText("2 of 4 labeled")).toBeTruthy();
  expect(screen.getByText("3 people have started")).toBeTruthy();
});

test("a dataset you've finished offers your labels instead of Label", async () => {
  await show(row({ progress: { items: 4, mine: 4, raters: 1 } }));
  expect(screen.queryByRole("link", { name: "Label" })).toBeNull();
  expect(screen.getByRole("link", { name: "Your labels" }).getAttribute("href")).toBe("/datasets/d1/mine");
  expect(screen.getByText("All 4 labeled")).toBeTruthy();
});

test("a dataset without merge requests says so, and owners can add some", async () => {
  await show(row({ can_manage: true, progress: { items: 0, mine: 0, raters: 0 } }));
  expect(screen.getByText("No merge requests yet")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Add merge requests" }).getAttribute("href")).toBe("/datasets/d1/edit#mrs");
  expect(screen.queryByRole("link", { name: "Label" })).toBeNull();
});

test("an owner who isn't listed as a rater manages but doesn't label", async () => {
  await show(row({ role: "owner", can_manage: true, can_rate: false }));
  expect(screen.queryByRole("link", { name: "Label" })).toBeNull();
  expect(screen.getByRole("link", { name: "Edit" })).toBeTruthy();
});
