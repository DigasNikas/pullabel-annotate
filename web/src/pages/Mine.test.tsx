import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { api, type Answer, type Dataset } from "../api";
import { getMR, type MergedMR } from "../forge";
import Mine from "./Mine";

vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), api: { get: vi.fn(), send: vi.fn() } }));
vi.mock("../forge", async (orig) => ({ ...(await orig<typeof import("../forge")>()), getMR: vi.fn() }));

const dataset: Dataset = {
  id: "d1",
  name: "risk",
  source_project_ids: [42],
  owner_id: 9,
  keys: [
    { key: "low", retired: false },
    { key: "high", retired: false },
    { key: "unsure", retired: true },
  ],
  members: [],
  role: "rater",
  can_manage: false,
  can_rate: true,
  can_export: false,
  hidden: [],
  progress: { items: 3, mine: 1, raters: 2, left: 2 },
};

const mr = (iid: number): MergedMR => ({
  project_id: 42,
  iid,
  title: `Title ${iid}`,
  author: { id: 7, username: "bo" },
  merged_at: "2026-06-01T00:00:00Z",
  web_url: `https://gitlab.example.com/acme/api/-/merge_requests/${iid}`,
  merge_sha: "abcdef1",
  head_sha: "1111111",
  changes_count: "3",
});

let answers: Answer[];

beforeEach(() => {
  answers = [
    { project_id: 42, mr_iid: 2, merge_sha: "abcdef1", label: null, skipped: true, at: "2026-12-07T10:02:00Z" },
    { project_id: 42, mr_iid: 1, merge_sha: "abcdef1", label: "low", skipped: false, at: "2026-12-07T10:01:00Z" },
  ];
  vi.mocked(api.get).mockImplementation(async (path: string) => (path.endsWith("/mine") ? answers : dataset));
  vi.mocked(api.send).mockResolvedValue(undefined);
  vi.mocked(getMR).mockImplementation(async (_p, iid) => mr(iid));
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function show() {
  render(
    <MemoryRouter initialEntries={["/datasets/d1/mine"]}>
      <Routes>
        <Route path="/datasets/:id/mine" element={<Mine />} />
      </Routes>
    </MemoryRouter>,
  );
}

const row = (title: string) => screen.getByText(title).closest("li") as HTMLElement;

test("Mine lists your answers with MR titles from GitLab", async () => {
  show();
  await screen.findByText("Title 1");
  expect(within(row("Title 1")).getByText("low", { selector: ".tape" })).toBeTruthy();
  expect(within(row("Title 2")).getByText(/Skipped/)).toBeTruthy();
  // Only labels raters can still use are offered.
  expect(within(row("Title 1")).queryByRole("button", { name: "unsure" })).toBeNull();
});

test("Mine changes a label, and turns a skip into a label", async () => {
  show();
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  await user.click(within(row("Title 1")).getByRole("button", { name: "high" }));
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("PUT", "/api/datasets/d1/items/42/1/label", { key: "high" }));
  await waitFor(() => expect(within(row("Title 1")).getByText("high", { selector: ".tape" })).toBeTruthy());
  await user.click(within(row("Title 2")).getByRole("button", { name: "low" }));
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("PUT", "/api/datasets/d1/items/42/2/label", { key: "low" }));
  await waitFor(() => expect(within(row("Title 2")).queryByText(/Skipped/)).toBeNull());
});

test("Mine takes an answer back, returning the MR to your queue", async () => {
  show();
  await screen.findByText("Title 1");
  await userEvent.setup().click(within(row("Title 1")).getByRole("button", { name: "Take back" }));
  await waitFor(() => expect(api.send).toHaveBeenCalledWith("DELETE", "/api/datasets/d1/items/42/1/label"));
  await waitFor(() => expect(screen.queryByText("Title 1")).toBeNull());
});

test("Mine says when there's nothing yet", async () => {
  answers = [];
  show();
  expect(await screen.findByText(/haven't labeled or skipped anything/)).toBeTruthy();
});

test("Mine pages a long list, and reads titles for the page on screen only, a few at a time", async () => {
  answers = Array.from({ length: 60 }, (_, i) => ({
    project_id: 42,
    mr_iid: i + 1,
    merge_sha: "abcdef1",
    label: "low",
    skipped: false,
    at: "2026-12-07T10:01:00Z",
  }));
  let active = 0;
  let peak = 0;
  vi.mocked(getMR).mockImplementation(async (_p, iid) => {
    active++;
    peak = Math.max(peak, active);
    await new Promise((r) => setTimeout(r, 2));
    active--;
    return mr(iid);
  });
  show();
  await screen.findByText("Title 25");
  expect(screen.queryByText("Title 26")).toBeNull();
  expect(getMR).toHaveBeenCalledTimes(25);
  expect(peak).toBeLessThanOrEqual(4);
  await userEvent.setup().click(screen.getByRole("button", { name: "Next page" }));
  await screen.findByText("Title 50");
  expect(screen.queryByText("Title 1")).toBeNull();
  expect(getMR).toHaveBeenCalledTimes(50);
});

test("Mine shows MR numbers, not titles, when the dataset hides titles", async () => {
  vi.mocked(api.get).mockImplementation(async (path: string) => (path.endsWith("/mine") ? answers : { ...dataset, hidden: ["title"] }));
  show();
  const link = await screen.findByRole("link", { name: "!1" });
  expect(link.getAttribute("href")).toBe("https://gitlab.example.com/acme/api/-/merge_requests/1");
  expect(screen.queryByText("Title 1")).toBeNull();
});

test("Mine links nowhere when the dataset hides forge links", async () => {
  vi.mocked(api.get).mockImplementation(async (path: string) =>
    path.endsWith("/mine") ? answers : { ...dataset, hidden: ["forge_links"] },
  );
  show();
  await screen.findByText("Title 1");
  expect(screen.queryAllByRole("link").filter((a) => a.getAttribute("href")?.startsWith("https://"))).toHaveLength(0);
});

// A click changed which buttons a row has, so a second one hit another label.
test("Mine's buttons stay where they are when an answer changes", async () => {
  show();
  await screen.findByText("Title 1");
  const user = userEvent.setup();
  const buttons = () => within(row("Title 1")).getAllByRole("button");
  const names = ["low", "high", "Skip", "Take back"];
  const pressed = () =>
    buttons()
      .filter((b) => b.getAttribute("aria-pressed") === "true")
      .map((b) => b.textContent);
  expect(buttons().map((b) => b.textContent)).toEqual(names);
  expect(pressed()).toEqual(["low"]);
  await user.click(within(row("Title 1")).getByRole("button", { name: "high" }));
  await waitFor(() => expect(pressed()).toEqual(["high"]));
  expect(buttons().map((b) => b.textContent)).toEqual(names);
  // Once more on the same one changes nothing.
  await user.click(within(row("Title 1")).getByRole("button", { name: "high" }));
  expect(api.send).toHaveBeenCalledTimes(1);
  await user.click(within(row("Title 1")).getByRole("button", { name: "Skip" }));
  await waitFor(() => expect(pressed()).toEqual(["Skip"]));
  expect(buttons().map((b) => b.textContent)).toEqual(names);
});

test("Mine says when a label you used has been retired since", async () => {
  answers[1].label = "unsure";
  show();
  await screen.findByText("Title 1");
  expect(within(row("Title 1")).getByText("retired")).toBeTruthy();
  expect(within(row("Title 2")).queryByText("retired")).toBeNull();
});

test("Mine names the project when the answers are from several", async () => {
  answers[1].project_id = 43;
  vi.mocked(getMR).mockImplementation(async (p, iid) => ({
    ...mr(iid),
    title: `Use \`x${iid}\``,
    web_url: `https://gitlab.example.com/acme/${p === 43 ? "web" : "api"}/-/merge_requests/${iid}`,
  }));
  show();
  expect(await screen.findByText("acme/web!1")).toBeTruthy();
  expect(await screen.findByText("acme/api!2")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Use x1" }).querySelector("code")?.textContent).toBe("x1");
});
