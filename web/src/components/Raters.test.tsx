import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { listMembers, listMyGroups, searchUsers } from "../forge";
import type { Option } from "./Picker";
import { Raters } from "./Raters";
import { SessionContext } from "../session";
import { testConfig } from "../test-helpers";

vi.mock("../forge", async (orig) => ({
  ...(await orig<typeof import("../forge")>()),
  listMembers: vi.fn(),
  listMyGroups: vi.fn(),
  searchUsers: vi.fn(),
}));

const alice = { id: 1, username: "alice", name: "Alice" };
const bruno = { id: 2, username: "bruno", name: "Bruno" };
const uma = { id: 3, username: "uma", name: "Uma" };
const me = { id: 9, username: "me", name: "Me" };

beforeEach(() => {
  vi.mocked(listMyGroups).mockResolvedValue([{ id: 7, full_path: "acme/eng", web_url: "" }]);
  vi.mocked(listMembers).mockImplementation(async (source) => (source.kind === "group" ? [alice, bruno, me] : [alice, uma, me]));
  vi.mocked(searchUsers).mockResolvedValue([]);
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function Harness({ groups = [], users = [] }: { groups?: Option[]; users?: Option[] }) {
  const [g, setG] = useState<Option[]>(groups);
  const [u, setU] = useState<Option[]>(users);
  return (
    <>
      <Raters projectIds={["42"]} groups={g} users={u} onGroups={setG} onUsers={setU} />
      <output data-testid="state">{JSON.stringify({ g: g.map((o) => o.value), u: u.map((o) => o.value) })}</output>
    </>
  );
}

const state = () => JSON.parse(screen.getByTestId("state").textContent!);
const heading = () => screen.getByRole("heading", { name: /Raters/ });

async function add(user: ReturnType<typeof userEvent.setup>, name: RegExp) {
  await user.click(screen.getByRole("button", { name: "+ Add a group or person" }));
  await user.click(screen.getByRole("combobox", { name: "Add a group or person" }));
  await user.click(await screen.findByRole("option", { name }));
}

test("Raters starts empty and says who labels", async () => {
  render(<Harness />);
  expect(heading().textContent).toContain("0 people");
  expect(screen.queryByText(/always included/)).toBeNull();
  expect(screen.getByText(/No raters yet/)).toBeTruthy();
});

test("Raters adds a group, counts its people and shows them when expanded", async () => {
  render(<Harness />);
  const user = userEvent.setup();
  await add(user, /^acme\/eng/);
  expect(state().g).toEqual(["acme/eng"]);
  const row = await screen.findByRole("listitem", { name: "acme/eng" });
  await within(row).findByText("3 people");
  // alice, bruno and me: 3 distinct people.
  await waitFor(() => expect(heading().textContent).toContain("3 people"));
  await user.click(within(row).getByRole("button", { name: "Show members of acme/eng" }));
  expect(within(row).getByText("@alice")).toBeTruthy();
  expect(within(row).getByText("@bruno")).toBeTruthy();
});

test("Raters adds a person from the project's members and counts them once", async () => {
  render(<Harness groups={[{ value: "acme/eng", label: "acme/eng" }]} />);
  const user = userEvent.setup();
  // alice is already in acme/eng; uma isn't.
  await add(user, /^@uma/);
  expect(state().u).toEqual(["3"]);
  const row = screen.getByRole("listitem", { name: "@uma" });
  expect(within(row).getByText(/added individually/)).toBeTruthy();
  await waitFor(() => expect(heading().textContent).toContain("4 people"));
  await add(user, /^@alice/);
  expect(within(screen.getByRole("listitem", { name: "@alice" })).getByText(/also in acme\/eng/)).toBeTruthy();
  await waitFor(() => expect(heading().textContent).toContain("4 people"));
});

test("Raters doesn't offer what's already in the list", async () => {
  render(<Harness groups={[{ value: "acme/eng", label: "acme/eng" }]} users={[{ value: "3", label: "@uma" }]} />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "+ Add a group or person" }));
  await user.click(screen.getByRole("combobox", { name: "Add a group or person" }));
  await screen.findByRole("option", { name: /^@alice/ });
  expect(screen.queryByRole("option", { name: /^acme\/eng/ })).toBeNull();
  expect(screen.queryByRole("option", { name: /^@uma/ })).toBeNull();
  // You can add yourself: owning a dataset doesn't make you a rater.
  expect(screen.getByRole("option", { name: /^@me/ })).toBeTruthy();
});

test("Raters removes a group or a person", async () => {
  render(<Harness groups={[{ value: "acme/eng", label: "acme/eng" }]} users={[{ value: "3", label: "@uma" }]} />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Remove acme/eng" }));
  await user.click(screen.getByRole("button", { name: "Remove @uma" }));
  expect(state()).toEqual({ g: [], u: [] });
  expect(heading().textContent).toContain("0 people");
});

test("Raters stops offering a group once it's added, so it can't be added twice", async () => {
  render(<Harness />);
  const user = userEvent.setup();
  await add(user, /^acme\/eng/);
  // The search box stays open for more picks; acme/eng must be gone from it.
  expect(screen.queryByRole("option", { name: /^acme\/eng/ })).toBeNull();
  expect(screen.getAllByRole("listitem", { name: "acme/eng" })).toHaveLength(1);
  expect(state().g).toEqual(["acme/eng"]);
});

const github = {
  user: { id: 1, username: "octo", admin: false },
  cfg: testConfig({ forge: "github", forge_url: "https://github.com", api_url: "https://api.github.com" }),
};

test("on GitHub, the picker speaks of organizations, teams and repositories", async () => {
  vi.mocked(listMyGroups).mockResolvedValue([
    { id: 7, full_path: "acme", web_url: "" },
    { id: 8, full_path: "acme/eng", web_url: "" },
  ]);
  const user = userEvent.setup();
  render(
    <SessionContext.Provider value={github}>
      <Harness />
    </SessionContext.Provider>,
  );
  await user.click(screen.getByRole("button", { name: "+ Add an organization, team or person" }));
  const box = screen.getByRole("combobox", { name: "Add an organization, team or person" });
  expect(box.getAttribute("placeholder")).toBe("Your organizations and teams, members of the repositories above, or anyone by name");
  const kinds = (await screen.findAllByRole("option")).map((o) => o.textContent).filter((text) => text?.startsWith("acme"));
  expect(kinds).toEqual(["acme organization", "acme/eng team"]);
  expect(screen.queryByText(/\bgroups?\b/)).toBeNull();
});

test("Raters puts the cursor in the field it opens", async () => {
  render(<Harness />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "+ Add a group or person" }));
  expect(document.activeElement).toBe(screen.getByRole("combobox", { name: "Add a group or person" }));
  await user.keyboard("@uma");
  await user.click(await screen.findByRole("option", { name: /^@uma/ }));
  expect(state().u).toEqual(["3"]);
});

// A forge may not list a repository's people to a read-only app (GitHub only
// lists collaborators to those who can write). Anyone can still be found by
// name, after the project's own members.
test("Raters finds people by name on the forge when the project lists none", async () => {
  vi.mocked(listMembers).mockResolvedValue([]);
  vi.mocked(searchUsers).mockImplementation(async (q) => (q === "digas" ? [{ id: 5, username: "DigasNikas", name: "" }, uma] : []));
  render(<Harness />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "+ Add a group or person" }));
  await user.type(screen.getByRole("combobox", { name: "Add a group or person" }), "digas");
  await user.click(await screen.findByRole("option", { name: /@DigasNikas/ }));
  await waitFor(() => expect(state().u).toEqual(["5"]));
});

test("Raters lists the project's members before other people with the name, once each", async () => {
  vi.mocked(searchUsers).mockResolvedValue([uma, { id: 4, username: "umar", name: "Umar" }]);
  render(<Harness />);
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "+ Add a group or person" }));
  await user.type(screen.getByRole("combobox", { name: "Add a group or person" }), "um");
  await screen.findByRole("option", { name: /@umar/ });
  const names = screen.getAllByRole("option").map((o) => o.textContent ?? "");
  expect(names.filter((n) => /@uma\b/.test(n))).toHaveLength(1);
  expect(names.findIndex((n) => /@uma\b/.test(n))).toBeLessThan(names.findIndex((n) => /@umar/.test(n)));
});
