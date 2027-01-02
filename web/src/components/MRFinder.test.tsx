import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { getMR, getProject, listMergedMRs, type MergedMR } from "../forge";
import { MRFinder, type FinderProject, type MRSelection } from "./MRFinder";

// Searching, and what happens while it runs and after. Adding what was found
// to a dataset is tested with the edit page, in DatasetMRs.test.tsx.

vi.mock("../forge", async (orig) => ({
  ...(await orig<typeof import("../forge")>()),
  getProject: vi.fn(),
  listMergedMRs: vi.fn(),
  getMR: vi.fn(),
}));

const mr = (iid: number, over: Partial<MergedMR> = {}): MergedMR => ({
  project_id: 42,
  iid,
  title: `t${iid}`,
  author: { id: 7, username: "a" },
  merged_at: "2026-06-01T00:00:00Z",
  web_url: "",
  merge_sha: "abcdef1",
  head_sha: "1111111",
  changes_count: null,
  ...over,
});

const api: FinderProject = { id: 42, label: "acme/api" };
const web: FinderProject = { id: 43, label: "acme/web" };
let selection: MRSelection | null = null;
const onSelection = (s: MRSelection | null) => void (selection = s);

beforeEach(() => {
  selection = null;
  vi.mocked(getProject).mockImplementation(async (id) => ({ id: Number(id), path_with_namespace: `p${id}`, web_url: "" }));
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const find = () => screen.getByRole("button", { name: "Find merged MRs" });

// A search that reads on until it's stopped, and says how far it is.
function endless() {
  const signals: AbortSignal[] = [];
  const report: ((read: number, total: number | null) => void)[] = [];
  vi.mocked(listMergedMRs).mockImplementation((_p, _f, o) => {
    signals.push(o!.signal!);
    report.push(o!.onProgress!);
    return new Promise((_, reject) => o!.signal!.addEventListener("abort", () => reject(o!.signal!.reason)));
  });
  return { signals, report };
}

test("both days of the range are searched", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue([mr(1)]);
  render(<MRFinder projects={[api]} onSelection={onSelection} />);
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Merged from"), "2021-09-06");
  await user.type(screen.getByLabelText("Merged until"), "2021-09-06");
  await user.click(find());
  await screen.findByText(/1 merged MR found/);
  // The client's upper bound is the first moment not wanted.
  expect(vi.mocked(listMergedMRs).mock.calls[0][1]).toMatchObject({ mergedAfter: "2021-09-06", mergedBefore: "2021-09-07" });
  expect(selection?.search).toMatchObject({ merged_after: "2021-09-06", merged_before: "2021-09-07" });
});

test("a search says how far it is, and can be stopped", async () => {
  const { signals, report } = endless();
  render(<MRFinder projects={[api, web]} onSelection={onSelection} />);
  const user = userEvent.setup();
  await user.click(find());
  act(() => report[0](100, 2816));
  expect(screen.getByText("Read 100 merge requests so far…")).toBeTruthy(); // the other project hasn't said
  act(() => report[1](100, 1184));
  expect(screen.getByText(`Read 200 of ${(4000).toLocaleString()} merge requests…`)).toBeTruthy();
  // What's being searched for can't change under the search.
  for (const name of ["Merged from", "Merged until", "Target branch", "acme/api"])
    expect((screen.getByLabelText(name) as HTMLInputElement).matches(":disabled")).toBe(true);
  await user.click(screen.getByRole("button", { name: "Stop" }));
  await waitFor(() => expect((find() as HTMLButtonElement).disabled).toBe(false));
  expect(signals.every((s) => s.aborted)).toBe(true);
  expect(screen.queryByText(/^Read /)).toBeNull();
  expect(document.querySelector(".error")).toBeNull();
});

test("a search stops when one project fails, the projects change or the page is left", async () => {
  const { signals } = endless();
  const forever = vi.mocked(listMergedMRs).getMockImplementation()!;
  vi.mocked(listMergedMRs).mockImplementation((p, f, o) =>
    p === 43 ? Promise.reject(new Error("The forge returned 500")) : forever(p, f, o),
  );
  const { rerender, unmount } = render(<MRFinder projects={[api, web]} onSelection={onSelection} />);
  const user = userEvent.setup();
  await user.click(find());
  expect(await screen.findByText(/The forge returned 500/)).toBeTruthy();
  expect(signals[0].aborted).toBe(true);

  rerender(<MRFinder projects={[api]} onSelection={onSelection} />);
  await user.click(find());
  expect(signals[1].aborted).toBe(false);
  rerender(<MRFinder projects={[{ id: 44, label: "acme/ios" }]} onSelection={onSelection} />);
  expect(signals[1].aborted).toBe(true);
  await waitFor(() => expect((find() as HTMLButtonElement).disabled).toBe(false));
  expect(document.querySelector(".error")).toBeNull();

  await user.click(find());
  unmount();
  expect(signals[2].aborted).toBe(true);
});

test("MRs picked by hand stay picked through another search, and the page says which won't be added", async () => {
  vi.mocked(listMergedMRs)
    .mockResolvedValueOnce([mr(1), mr(2), mr(3)])
    .mockResolvedValueOnce([mr(3), mr(4)])
    .mockResolvedValue([mr(1), mr(2)]);
  render(<MRFinder projects={[api]} onSelection={onSelection} />);
  const user = userEvent.setup();
  await user.click(find());
  await user.selectOptions(await screen.findByLabelText("Sampling"), "manual");
  for (const n of [1, 2, 3]) await user.click(screen.getByRole("checkbox", { name: `!${n} t${n}` }));
  expect(selection?.refs.map((r) => r.mr_iid)).toEqual([1, 2, 3]);
  expect(screen.queryByText(/won't be added/)).toBeNull();

  await user.click(find());
  await screen.findByText(/2 merged MRs found/);
  expect(selection?.refs.map((r) => r.mr_iid)).toEqual([3]);
  expect(screen.getByText("2 picked earlier aren't in this list and won't be added.")).toBeTruthy();
  // "Pick all" adds to them.
  await user.click(screen.getByRole("button", { name: "Pick all" }));
  expect(selection?.refs.map((r) => r.mr_iid)).toEqual([3, 4]);

  await user.click(find());
  await screen.findByRole("checkbox", { name: "!1 t1" });
  expect(selection?.refs.map((r) => r.mr_iid)).toEqual([1, 2]);
  await user.click(screen.getByRole("button", { name: "Clear" }));
  expect(selection).toBeNull();
  expect(screen.queryByText(/won't be added/)).toBeNull();
});

test("the list to pick from names the project when there are several", async () => {
  vi.mocked(listMergedMRs).mockImplementation(async (p) => [mr(1, { project_id: p, title: "`t1`" })]);
  const { rerender } = render(<MRFinder projects={[api, web]} onSelection={onSelection} />);
  const user = userEvent.setup();
  await user.click(find());
  await user.selectOptions(await screen.findByLabelText("Sampling"), "manual");
  expect(screen.getByRole("checkbox", { name: "acme/api!1 t1" })).toBeTruthy(); // and code in titles as code
  expect(screen.getByRole("checkbox", { name: "acme/web!1 t1" })).toBeTruthy();
  rerender(<MRFinder projects={[api]} onSelection={onSelection} />);
  await user.click(find());
  expect(await screen.findByRole("checkbox", { name: "!1 t1" })).toBeTruthy();
});

// GitHub's list brings no counts. Until they're read, nothing is left out yet.
test("turning on a filter that needs counts doesn't first say that nothing matches", async () => {
  vi.mocked(listMergedMRs).mockResolvedValue([mr(1), mr(2)]);
  vi.mocked(getMR).mockImplementation(async (_p, iid) => mr(iid, { comments: 3 }));
  render(<MRFinder projects={[api]} onSelection={onSelection} />);
  const user = userEvent.setup();
  await user.click(find());
  const narrow = (await screen.findByText("Narrow them down")).closest("details")!;
  const gone: string[] = [];
  const watch = new MutationObserver((list) => list.forEach((m) => m.removedNodes.forEach((n) => gone.push(n.textContent ?? ""))));
  watch.observe(narrow, { childList: true, subtree: true });
  await user.click(screen.getByRole("checkbox", { name: "Has comments" }));
  expect(await within(narrow).findByText("2 of 2 match.")).toBeTruthy();
  watch.disconnect();
  expect(gone.length).toBeGreaterThan(0);
  expect(gone.filter((t) => /^0 of 2 match/.test(t))).toEqual([]);
});
