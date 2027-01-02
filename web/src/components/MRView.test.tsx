import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { getMRCommits, getMRDiffs, getMRDiscussions, getRawFile, type FileDiff, type MergedMR } from "../forge";
import { MRView } from "./MRView";

vi.mock("../forge", async (orig) => ({
  ...(await orig<typeof import("../forge")>()),
  getMRDiffs: vi.fn(),
  getRawFile: vi.fn(),
  getMRCommits: vi.fn(),
  getMRDiscussions: vi.fn(),
}));

const mr: MergedMR = {
  project_id: 42,
  iid: 7,
  title: "Retry webhooks",
  author: { id: 3, username: "bo" },
  merged_at: "2026-06-01T00:00:00Z",
  web_url: "https://gitlab.example.com/acme/api/-/merge_requests/7",
  merge_sha: "abcdef1",
  changes_count: "3",
  description: "**Why**: retries were lost.\n\n<img src=x onerror=alert(1)>",
  head_sha: "head123",
};

const files: FileDiff[] = [
  {
    old_path: "retry.go",
    new_path: "retry.go",
    diff: "@@ -1,3 +1,3 @@\n package retry\n-const max = 3\n+const max = 5\n \n@@ -10,2 +10,2 @@ func Do() {\n-\treturn nil\n+\treturn err\n }\n",
  },
  { old_path: "old.txt", new_path: "new.txt", renamed_file: true, diff: "" },
  { old_path: "gone.go", new_path: "gone.go", deleted_file: true, diff: "@@ -1 +0,0 @@\n-package gone\n" },
  { old_path: "big.json", new_path: "big.json", too_large: true, diff: "" },
];

beforeEach(() => {
  localStorage.clear();
  Element.prototype.scrollIntoView = vi.fn();
  vi.mocked(getMRDiffs).mockResolvedValue(files);
  vi.mocked(getRawFile).mockResolvedValue(Array.from({ length: 12 }, (_, i) => `line ${i + 1}`).join("\n") + "\n");
  vi.mocked(getMRCommits).mockResolvedValue([
    { id: "c1", short_id: "c1", title: "Raise retry limit", author_name: "Bo", created_at: "2026-06-01T00:00:00Z", web_url: "w" },
  ]);
  vi.mocked(getMRDiscussions).mockResolvedValue([
    {
      id: "d1",
      notes: [
        {
          id: 1,
          body: "Is 5 enough?",
          author: { username: "uma" },
          created_at: "2026-06-01T00:00:00Z",
          system: false,
          resolved: true,
          position: { new_path: "retry.go", new_line: 2 },
        },
      ],
    },
  ]);
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

const changes = async (user: ReturnType<typeof userEvent.setup>) => {
  await user.click(screen.getByRole("tab", { name: /Changes/ }));
  return screen.findByRole("region", { name: "retry.go" });
};

test("MRView shows the description as Markdown, never raw HTML", async () => {
  const { container } = render(<MRView mr={mr} headSha="head123" />);
  expect(await screen.findByText("Why", { selector: "strong" })).toBeTruthy();
  expect(container.querySelector("img")).toBeNull();
});

test("MRView lists the changed files with their counts and kinds", async () => {
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  await changes(user);
  const tree = screen.getByRole("navigation", { name: "Files" });
  expect(within(tree).getByText("retry.go").closest("li")?.textContent).toMatch(/\+2.*−2/);
  expect(within(tree).getByText(/new\.txt/)).toBeTruthy();
  expect(screen.getByText(/renamed from old\.txt/)).toBeTruthy();
  expect(screen.getByRole("region", { name: "gone.go" }).textContent).toMatch(/deleted/i);
  expect(screen.getByRole("region", { name: "big.json" }).textContent).toMatch(/too large to show here/);
});

test("MRView colours the code", async () => {
  const { container } = render(<MRView mr={mr} headSha="head123" />);
  await changes(userEvent.setup());
  await waitFor(() => expect(container.querySelector(".hljs-keyword")).toBeTruthy());
});

test("MRView switches to side by side and remembers it", async () => {
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  const file = await changes(user);
  expect(within(file).getByRole("table").className).toContain("unified");
  await user.click(screen.getByRole("button", { name: "Side by side" }));
  expect(within(file).getByRole("table").className).toContain("split");
  expect(localStorage.getItem("pullabel.diff_view")).toBe("split");
});

test("MRView: marking a file viewed folds it, and collapse all folds the rest", async () => {
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  const file = await changes(user);
  await user.click(within(file).getByRole("checkbox", { name: "Viewed" }));
  expect(within(file).queryByRole("table")).toBeNull();
  expect(screen.getByRole("navigation", { name: "Files" }).textContent).toMatch(/1 of 4 viewed/);
  await user.click(screen.getByRole("button", { name: "Expand all" }));
  expect(within(file).getByRole("table")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Collapse all" }));
  expect(within(file).queryByRole("table")).toBeNull();
});

test("MRView shows more context from the file at the MR's head commit", async () => {
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  const file = await changes(user);
  await user.click(within(file).getByRole("button", { name: /Show 6 hidden lines/ }));
  await waitFor(() => expect(getRawFile).toHaveBeenCalledWith(42, "retry.go", "head123"));
  // The shown lines are coloured too, so their text may be split across spans.
  await waitFor(() => expect(file.textContent).toMatch(/line 4/));
  expect(file.textContent).toMatch(/line 9/);
  expect(file.textContent).not.toMatch(/line 10/);
});

test("MRView keys: d switches tabs, n and p move between files", async () => {
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  await user.keyboard("d");
  await screen.findByRole("region", { name: "retry.go" });
  await user.keyboard("n");
  expect(Element.prototype.scrollIntoView).toHaveBeenCalled();
  await user.keyboard("d");
  expect(screen.getByRole("tab", { name: /Description/ }).getAttribute("aria-selected")).toBe("true");
});

test("MRView: the changes keep their place while you look at another tab, which starts at its top", async () => {
  const scrolled = vi.spyOn(window, "scrollTo");
  const y = vi.spyOn(window, "scrollY", "get");
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  const intoView = vi.mocked(Element.prototype.scrollIntoView);
  const tabs = screen.getByRole("tablist");
  await user.keyboard("d");
  await screen.findByRole("region", { name: "retry.go" });
  // Nothing to go back to yet. "nearest" moves the page only if the tabs are off screen.
  expect(scrolled).not.toHaveBeenCalled();
  expect(intoView.mock.contexts).toEqual([tabs]);
  expect(intoView).toHaveBeenLastCalledWith({ block: "nearest" });
  y.mockReturnValue(3000);
  await user.keyboard("d");
  expect(intoView.mock.contexts).toEqual([tabs, tabs]);
  expect(scrolled).not.toHaveBeenCalled();
  y.mockReturnValue(40);
  await user.keyboard("d");
  expect(scrolled).toHaveBeenCalledExactlyOnceWith(0, 3000);
  expect(intoView).toHaveBeenCalledTimes(2);
  // The same with the mouse, and for the other tabs.
  y.mockReturnValue(500);
  await user.click(screen.getByRole("tab", { name: "Commits" }));
  expect(intoView).toHaveBeenCalledTimes(3);
  await user.click(screen.getByRole("tab", { name: /Changes/ }));
  expect(scrolled).toHaveBeenLastCalledWith(0, 500);
});

test("MRView lists commits and comment threads", async () => {
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("tab", { name: /Commits/ }));
  expect(await screen.findByText("Raise retry limit")).toBeTruthy();
  await user.click(screen.getByRole("tab", { name: /Discussions/ }));
  const thread = await screen.findByText("Is 5 enough?");
  expect(thread.closest("article")?.textContent).toMatch(/retry\.go, line 2/);
  expect(thread.closest("article")?.textContent).toMatch(/Resolved/);
});

test("MRView hides comments posted after the merge until asked: they can say how the change turned out", async () => {
  const note = (id: number, body: string, created_at: string) => ({ id, body, author: { username: "uma" }, created_at, system: false });
  vi.mocked(getMRDiscussions).mockResolvedValue([
    { id: "d1", notes: [note(1, "Is 5 enough?", "2026-05-31T10:00:00Z"), note(2, "This caused the outage", "2026-06-03T00:00:00Z")] },
    { id: "d2", notes: [note(3, "Reverting", "2026-06-04T00:00:00Z")] },
  ]);
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("tab", { name: /Discussions/ }));
  await screen.findByText("Is 5 enough?");
  expect(screen.queryByText("This caused the outage")).toBeNull();
  expect(screen.queryByText("Reverting")).toBeNull();
  await user.click(screen.getByRole("button", { name: /Show 2 comments from after the merge/ }));
  const late = await screen.findByText("This caused the outage");
  expect(late.closest(".note")?.textContent).toMatch(/after the merge/i);
  expect(screen.getByText("Reverting")).toBeTruthy();
});

test("MRView reads more context at the stored head commit, not the forge's current one", async () => {
  render(<MRView mr={mr} headSha="stored1" />);
  const user = userEvent.setup();
  const file = await changes(user);
  await user.click(within(file).getByRole("button", { name: /Show 6 hidden lines/ }));
  await waitFor(() => expect(getRawFile).toHaveBeenCalledWith(42, "retry.go", "stored1"));
});

test("MRView leaves out the parts the dataset hides", async () => {
  render(<MRView mr={mr} headSha="head123" hidden={["discussions", "commits"]} />);
  expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual(["Description", "Changes"]);
});

test("MRView with one part left shows it without tabs, starting there", async () => {
  render(<MRView mr={mr} headSha="head123" hidden={["description", "commits", "discussions"]} />);
  expect(screen.queryByRole("tablist")).toBeNull();
  expect(await screen.findByRole("region", { name: "retry.go" })).toBeTruthy();
  expect(screen.queryByText(/retries were lost/)).toBeNull();
});

test("MRView starts on the first part shown, and d never opens a hidden one", async () => {
  render(<MRView mr={mr} headSha="head123" hidden={["description"]} />);
  expect(screen.getByRole("tab", { name: /Changes/ }).getAttribute("aria-selected")).toBe("true");
  await userEvent.setup().keyboard("d");
  expect(screen.queryByText(/retries were lost/)).toBeNull();
  expect(screen.getByRole("tab", { name: /Changes/ }).getAttribute("aria-selected")).toBe("true");
});

test("MRView keys work right after marking a file viewed", async () => {
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  const file = await changes(user);
  await user.click(within(file).getByRole("checkbox", { name: "Viewed" }));
  vi.mocked(Element.prototype.scrollIntoView).mockClear();
  await user.keyboard("n");
  expect(Element.prototype.scrollIntoView).toHaveBeenCalledTimes(1);
  await user.keyboard("d");
  expect(screen.getByRole("tab", { name: "Description" }).getAttribute("aria-selected")).toBe("true");
});

test("MRView's file list tells files with the same name apart, and says when none match", async () => {
  vi.mocked(getMRDiffs).mockResolvedValue(
    ["cmd/pr/main_test.go", "cmd/issue/main_test.go", "go.mod"].map((p) => ({ old_path: p, new_path: p, diff: "@@ -1 +1 @@\n-a\n+b\n" })),
  );
  render(<MRView mr={mr} headSha="head123" />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("tab", { name: /Changes/ }));
  const list = within(await screen.findByRole("navigation", { name: "Files" }));
  expect(list.getAllByRole("button").map((b) => b.textContent)).toEqual(["pr/main_test.go", "issue/main_test.go", "go.mod"]);
  await user.type(list.getByLabelText("Filter files"), "issue");
  // Narrowing the list doesn't rename what's left in it.
  expect(list.getAllByRole("button").map((b) => b.textContent)).toEqual(["issue/main_test.go"]);
  await user.type(list.getByLabelText("Filter files"), "zzz");
  expect(list.queryAllByRole("button")).toEqual([]);
  expect(list.getByText("No file matches.")).toBeTruthy();
});

test("MRView doesn't offer the rest of a new file: its change is all of it", async () => {
  vi.mocked(getMRDiffs).mockResolvedValue([
    { old_path: "new.go", new_path: "new.go", new_file: true, diff: "@@ -0,0 +1,2 @@\n+package new\n+\n" },
    { old_path: "old.go", new_path: "old.go", diff: "@@ -1 +1 @@\n-a\n+b\n" },
  ]);
  render(<MRView mr={mr} headSha="head123" />);
  await userEvent.setup().click(screen.getByRole("tab", { name: /Changes/ }));
  const rest = { name: "Show the rest of the file" };
  expect(within(await screen.findByRole("region", { name: "old.go" })).getByRole("button", rest)).toBeTruthy();
  expect(within(screen.getByRole("region", { name: "new.go" })).queryByRole("button", rest)).toBeNull();
});

test("MRView shows code in a commit's title as code", async () => {
  vi.mocked(getMRCommits).mockResolvedValue([
    { id: "c1", short_id: "c1", title: "Raise `max`", author_name: "Bo", created_at: "2026-06-01T00:00:00Z", web_url: "w" },
  ]);
  render(<MRView mr={mr} headSha="head123" />);
  await userEvent.setup().click(screen.getByRole("tab", { name: "Commits" }));
  expect((await screen.findByRole("link", { name: "Raise max" })).querySelector("code")?.textContent).toBe("max");
});
