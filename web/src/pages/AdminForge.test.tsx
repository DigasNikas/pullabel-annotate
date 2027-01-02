import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { StrictMode } from "react";
import { BrowserRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { AdminForge, Counts } from "../admin";
import App from "../App";
import { serveUnder } from "../test-helpers";

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

const acme: AdminForge & Counts = {
  slug: "acme",
  name: "Acme GitLab",
  kind: "gitlab",
  url: "https://gitlab.acme.com",
  client_id: "app-1",
  token_login: false,
  allowed_groups: ["acme/eng", "acme/ops"],
  admins: ["id:7"],
  address: "https://pullabel.example.com/acme/",
  datasets: 3,
  answers: 412,
  sessions: 5,
};

const notAnAddress = "--url must be the forge's http:// or https:// address, such as https://gitlab.example.com";

// serve stands for the server: it keeps the forges, and notes what it's asked.
// refuse has the sentence to refuse a request with, until it's taken out.
function serve(...forges: (AdminForge & Counts)[]) {
  const s = { forges, signedIn: true, refuse: {} as Record<string, string>, asked: [] as { ask: string; body: unknown }[] };
  vi.stubGlobal("fetch", async (path: string, init: RequestInit = {}) => {
    const ask = `${init.method} ${path}`;
    const body = init.body ? JSON.parse(String(init.body)) : undefined;
    s.asked.push({ ask, body });
    if (!s.signedIn) return json({ error: "unauthenticated" }, 401);
    if (s.refuse[ask]) return json({ error: s.refuse[ask] }, 400);
    switch (ask) {
      case "GET /api/admin/forges":
        return json({ forges: s.forges });
      case "POST /api/admin/forges":
        s.forges.push({ ...body, address: `https://pullabel.example.com/${body.slug}/`, datasets: 0, answers: 0, sessions: 0 });
        return json(s.forges.at(-1), 201);
      case "POST /api/admin/app":
        if (!body.url.startsWith("http")) return json({ error: notAnAddress }, 400);
        if (body.kind === "forgejo") return json({ kind: body.kind, no_app: true, note: "Forgejo needs no app." });
        return json({
          kind: body.kind,
          app: "an OAuth application",
          page: `${body.url}/applications`,
          fields: [
            { name: "Redirect URI", value: "https://pullabel.example.com/callback" },
            { name: "Scopes", value: "read_api" },
          ],
          note: "Or create it under a group to share it.",
        });
      case "POST /api/admin/test":
        return json({
          checks: [
            { name: "forge", status: "ok", detail: `${body.url}/api/v4 answers` },
            { name: "app", status: "fail", detail: `the forge doesn't accept client ID ${body.client_id}: check --client-id` },
          ],
        });
    }
    const [, slug, sessions] = path.match(/^\/api\/admin\/forges\/([^/]+)(\/sessions)?$/) ?? [];
    const f = s.forges.find((x) => x.slug === slug);
    if (!f) return json({ error: `there's no forge "${slug}"` }, 404);
    if (sessions) {
      const ended = f.sessions;
      f.sessions = 0;
      return json({ sessions: ended });
    }
    if (init.method === "PATCH") {
      // Everyone on a forge that moves is signed out.
      if (body.slug) Object.assign(f, { sessions: 0, address: `https://pullabel.example.com/${body.slug}/` });
      Object.assign(f, body);
    }
    if (init.method === "DELETE") {
      s.forges = s.forges.filter((x) => x !== f);
      return new Response(null, { status: 204 });
    }
    return json(f);
  });
  return s;
}
type Server = ReturnType<typeof serve>;

// sent gives the bodies of these requests, in order.
const sent = (s: Server, ask: string) => s.asked.filter((a) => a.ask === ask).map((a) => a.body);

function open(address: string) {
  history.replaceState(null, "", address);
  render(
    <StrictMode>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </StrictMode>,
  );
  return userEvent.setup();
}

const field = (label: string) => screen.getByLabelText<HTMLInputElement>(label);
const button = (name: string | RegExp) => screen.getByRole<HTMLButtonElement>("button", { name });
const tokens = "Let people sign in with a read-only personal access token";

// retype replaces what's in a field.
async function retype(user: ReturnType<typeof userEvent.setup>, label: string, text: string) {
  await user.clear(field(label));
  await user.type(field(label), text);
}

beforeEach(() => serveUnder("", "npx pullabel-annotate"));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, "", "/");
});

test("the type gives the forge's address, until one is typed", async () => {
  serve();
  const user = open("/admin/new");
  await screen.findByText(/Create an OAuth application/);
  expect(field("Forge address").value).toBe("https://gitlab.com");
  for (const [type, address] of [
    ["GitHub", "https://github.com"],
    ["Gitea", "https://gitea.com"],
    ["Forgejo", "https://codeberg.org"],
  ]) {
    await user.selectOptions(screen.getByLabelText("Type"), type);
    expect(field("Forge address").value).toBe(address);
  }
  await retype(user, "Forge address", "https://git.acme.com");
  await user.selectOptions(screen.getByLabelText("Type"), "GitLab");
  expect(field("Forge address").value).toBe("https://git.acme.com");
});

test("the name suggests the address, until one is typed", async () => {
  serve();
  const user = open("/admin/new");
  await user.type(await screen.findByLabelText("Name"), "GitLab (partners)");
  expect(field("Address").value).toBe("gitlab-partners");
  await retype(user, "Address", "partners");
  await user.type(field("Name"), " 2");
  expect(field("Address").value).toBe("partners");
});

test("the form says how to make the app, and copies the address it needs", async () => {
  const s = serve();
  const user = open("/admin/new");
  const page = await screen.findByRole("link", { name: "gitlab.com/applications" });
  expect(page.getAttribute("href")).toBe("https://gitlab.com/applications");
  expect(screen.getByText("read_api")).toBeTruthy();
  await user.click(button("Copy"));
  await screen.findByRole("button", { name: "Copied" });
  expect(await navigator.clipboard.readText()).toBe("https://pullabel.example.com/callback");

  // Another address is asked about once its field is left, another type at once.
  await retype(user, "Forge address", "https://git.acme.com");
  expect(screen.getByRole("link", { name: "gitlab.com/applications" })).toBeTruthy();
  await user.tab();
  await screen.findByRole("link", { name: "git.acme.com/applications" });
  await user.selectOptions(screen.getByLabelText("Type"), "Gitea");
  await waitFor(() => expect(sent(s, "POST /api/admin/app").at(-1)).toEqual({ kind: "gitea", url: "https://git.acme.com" }));
});

// Browsers only let pages copy over https:// and on localhost.
test("there's no Copy where the browser can't", async () => {
  serve();
  open("/admin/new");
  vi.stubGlobal("navigator", { ...navigator, clipboard: undefined });
  await screen.findByText("https://pullabel.example.com/callback");
  expect(screen.queryByRole("button", { name: "Copy" })).toBeNull();
});

test("an address no forge can have: why it's refused stands where the app was", async () => {
  serve();
  const user = open("/admin/new");
  await screen.findByText(/Create an OAuth application/);
  await retype(user, "Forge address", "gitlab.acme.com");
  await user.tab();
  await screen.findByText("“Forge address” must be the forge's http:// or https:// address, such as https://gitlab.example.com");
  expect(screen.queryByText(/Create an OAuth application/)).toBeNull();
});

test("Add forge sends the eight settings, once, and leads to the list", async () => {
  const s = serve();
  const user = open("/admin/new");
  await user.type(await screen.findByLabelText("Name"), "GitLab");
  await user.type(field("Application ID"), "app-2");
  await user.type(field("Who can sign in"), "acme/eng, acme/ops,");
  await user.type(field("Admins"), "id:7,uma");
  await user.dblClick(button("Add forge"));
  await screen.findByRole("heading", { name: "Forges" });
  await screen.findByText("https://pullabel.example.com/gitlab/");
  expect(location.pathname).toBe("/admin");
  expect(sent(s, "POST /api/admin/forges")).toEqual([
    {
      slug: "gitlab",
      name: "GitLab",
      kind: "gitlab",
      url: "https://gitlab.com",
      client_id: "app-2",
      token_login: false,
      allowed_groups: ["acme/eng", "acme/ops"],
      admins: ["id:7", "uma"],
    },
  ]);
});

test("Forgejo takes no app, and always tokens", async () => {
  const s = serve();
  const user = open("/admin/new");
  await user.type(await screen.findByLabelText("Application ID"), "typed-before");
  await user.selectOptions(screen.getByLabelText("Type"), "Forgejo");
  await screen.findByText("Forgejo needs no app.");
  expect(screen.getByText("With tokens people make on the forge. Pullabel can only read.")).toBeTruthy();
  expect(screen.queryByText(/an app on the forge|No app is needed/)).toBeNull();
  expect(screen.queryByLabelText(/(Application|Client) ID/)).toBeNull();
  const tick = screen.getByRole<HTMLInputElement>("checkbox", { name: new RegExp(tokens) });
  expect([tick.checked, tick.disabled]).toEqual([true, true]);
  await user.type(field("Name"), "Codeberg");
  await user.type(field("Who can sign in"), "*");
  await user.click(button("Add forge"));
  await screen.findByRole("heading", { name: "Forges" });
  expect(sent(s, "POST /api/admin/forges")).toEqual([
    expect.objectContaining({ client_id: "", token_login: true, allowed_groups: ["*"], admins: [], url: "https://codeberg.org" }),
  ]);
});

test("a name no address can be made of leaves the address to type", async () => {
  const s = serve();
  const user = open("/admin/new");
  await user.type(await screen.findByLabelText("Name"), "Отдел");
  await user.type(field("Who can sign in"), "acme");
  expect(field("Address").value).toBe("");
  expect(field("Address").required).toBe(true);
  await user.click(button("Add forge"));
  expect(sent(s, "POST /api/admin/forges")).toEqual([]);
});

test("a refusal is in the form's words, and what was typed stays", async () => {
  const s = serve();
  s.refuse["POST /api/admin/forges"] = `slug can't be "admin": Pullabel uses that address itself`;
  const user = open("/admin/new");
  await user.type(await screen.findByLabelText("Name"), "Admin");
  await user.type(field("Who can sign in"), "acme");
  await user.click(button("Add forge"));
  expect((await screen.findByRole("alert")).textContent).toBe(`“Address” can't be "admin": Pullabel uses that address itself`);
  expect([field("Name").value, field("Address").value, field("Who can sign in").value]).toEqual(["Admin", "admin", "acme"]);
  expect(button("Add forge").disabled).toBe(false);
});

test("a session that ends while the form is filled in costs nothing that was typed", async () => {
  const s = serve();
  const user = open("/admin/new");
  await user.type(await screen.findByLabelText("Name"), "GitLab");
  await user.type(field("Who can sign in"), "acme");
  const ended = "Your sign-in has ended. Make a new link with “npx pullabel-annotate admin”, open it in another tab, then try again here.";

  s.signedIn = false;
  await user.selectOptions(screen.getByLabelText("Type"), "GitHub"); // asks about the app
  await screen.findByText(ended);
  await user.click(button("Add forge"));
  expect((await screen.findByRole("alert")).textContent).toBe(ended);
  expect([field("Name").value, field("Who can sign in").value]).toEqual(["GitLab", "acme"]);

  s.signedIn = true; // in another tab
  await user.click(button("Try again")); // for what to enter on the forge
  await screen.findByText("read_api");
  expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  expect([field("Name").value, field("Who can sign in").value]).toEqual(["GitLab", "acme"]);
  await user.click(button("Add forge"));
  await screen.findByText("https://pullabel.example.com/gitlab/");
});

test.each(["/admin/new", "/admin/edit/acme"])("%s without a session says how to get in", async (address) => {
  serve(acme).signedIn = false;
  open(address);
  await screen.findByRole("heading", { name: "Admin" });
  expect(screen.getByRole("main").textContent).toMatch(/Run this where it runs, and open the link it prints: npx pullabel-annotate admin$/);
});

test("the list leads to a forge's settings, with its type and address settled", async () => {
  serve({ ...acme });
  const user = open("/admin");
  await user.click(await screen.findByRole("link", { name: "Edit Acme GitLab" }));
  await screen.findByRole("heading", { name: "Edit Acme GitLab" });
  expect(screen.queryByLabelText("Type")).toBeNull();
  expect(screen.queryByLabelText("Forge address")).toBeNull();
  expect(screen.getByText("https://gitlab.acme.com")).toBeTruthy();
  expect(screen.getByText("They can't change: the datasets here belong to that forge.")).toBeTruthy();
  expect(["Name", "Address", "Application ID", "Who can sign in", "Admins"].map((l) => field(l).value)).toEqual([
    "Acme GitLab",
    "acme",
    "app-1",
    "acme/eng, acme/ops",
    "id:7",
  ]);
});

test("saving sends what changed and nothing else, also when it's changed back", async () => {
  const s = serve({ ...acme });
  const user = open("/admin/edit/acme");
  await screen.findByRole("heading", { name: "Edit Acme GitLab" });
  await retype(user, "Name", "Acme");
  await user.click(button("Save changes"));
  await screen.findByText("Saved.");
  await user.type(field("Name"), " GitLab");
  expect(screen.queryByText("Saved.")).toBeNull();
  await user.click(button("Save changes"));
  await screen.findByText("Saved.");
  await user.click(button("Save changes")); // nothing to send
  expect(sent(s, "PATCH /api/admin/forges/acme")).toEqual([{ name: "Acme" }, { name: "Acme GitLab" }]);
});

test("saving doesn't bring back what a command changed since", async () => {
  const s = serve({ ...acme });
  const user = open("/admin/edit/acme");
  await screen.findByRole("heading", { name: "Edit Acme GitLab" });
  s.forges[0].allowed_groups = ["acme/new"];
  await user.type(field("Name"), " 2");
  await user.click(button("Save changes"));
  await screen.findByText("Saved.");
  expect(field("Who can sign in").value).toBe("acme/new"); // and it's on the page now
  await user.click(screen.getByRole("checkbox"));
  await user.click(button("Save changes"));
  await screen.findByText("Saved.");
  expect(sent(s, "PATCH /api/admin/forges/acme")).toEqual([{ name: "Acme GitLab 2" }, { token_login: true }]);
  expect(s.forges[0].allowed_groups).toEqual(["acme/new"]);
});

test("nor what was saved here before a command changed it", async () => {
  const s = serve({ ...acme });
  const user = open("/admin/edit/acme");
  await screen.findByRole("heading", { name: "Edit Acme GitLab" });
  await retype(user, "Who can sign in", "acme/here");
  await user.click(button("Save changes"));
  await screen.findByText("Saved.");
  s.forges[0].allowed_groups = ["acme/command"];
  await user.type(field("Name"), " 2");
  await user.click(button("Save changes"));
  await screen.findByText("Saved.");
  expect(field("Who can sign in").value).toBe("acme/command");
  expect(sent(s, "PATCH /api/admin/forges/acme").at(-1)).toEqual({ name: "Acme GitLab 2" });
});

test("lists are saved as lists, and can be emptied", async () => {
  const s = serve({ ...acme });
  const user = open("/admin/edit/acme");
  await screen.findByRole("heading", { name: "Edit Acme GitLab" });
  await retype(user, "Who can sign in", "acme, partners");
  await user.clear(field("Admins"));
  await user.click(button("Save changes"));
  await screen.findByText("Saved.");
  expect(sent(s, "PATCH /api/admin/forges/acme")).toEqual([{ allowed_groups: ["acme", "partners"], admins: [] }]);
});

test("a new address says what it costs, then moves the page", async () => {
  const s = serve({ ...acme });
  const user = open("/admin/edit/acme");
  await screen.findByRole("heading", { name: "Edit Acme GitLab" });
  const cost = "Old links to /acme stop working, and everyone on it signs in again (it ends 5 sessions).";
  expect(screen.queryByText(cost)).toBeNull();
  await retype(user, "Address", "acme-2");
  await screen.findByText(cost);
  expect(sent(s, "PATCH /api/admin/forges/acme")).toEqual([]);
  await user.click(button("Save changes"));
  await screen.findByText("Saved.");
  await waitFor(() => expect(location.pathname).toBe("/admin/edit/acme-2"));
  expect(screen.queryByText(/Old links/)).toBeNull();

  // The page is the same forge's from then on.
  await user.type(field("Name"), "!");
  await user.click(button("Save changes"));
  await waitFor(() => expect(sent(s, "PATCH /api/admin/forges/acme-2")).toEqual([{ name: "Acme GitLab!" }]));
  await retype(user, "Address", "acme");
  await screen.findByText("Old links to /acme-2 stop working, and everyone on it signs in again.");
});

test("what was typed for one forge never ends up in another", async () => {
  serve({ ...acme }, { ...acme, slug: "partners", name: "Partners" });
  const user = open("/admin/edit/acme");
  await screen.findByRole("heading", { name: "Edit Acme GitLab" });
  await user.type(field("Name"), " 2");
  // From one to the other at once, as the browser's history can.
  history.pushState(null, "", "/admin/edit/partners");
  window.dispatchEvent(new PopStateEvent("popstate"));
  await screen.findByRole("heading", { name: "Edit Partners" });
  expect(field("Name").value).toBe("Partners");
});

test("a forge that isn't there says so", async () => {
  serve();
  open("/admin/edit/gone");
  await screen.findByText(`Couldn't load the forge: there's no forge "gone"`);
  expect(screen.getByRole("link", { name: /Forges/ }).getAttribute("href")).toBe("/admin");
});

test("Test connection tries what's in the form, and its answer goes once that changes", async () => {
  const s = serve({ ...acme });
  const user = open("/admin/edit/acme");
  await screen.findByRole("heading", { name: "Edit Acme GitLab" });
  await retype(user, "Application ID", "app-9");
  await user.click(button("Test connection"));
  const checks = await screen.findByRole("list", { name: "Connection test" });
  expect(sent(s, "POST /api/admin/test")).toEqual([{ kind: "gitlab", url: "https://gitlab.acme.com", client_id: "app-9" }]);
  expect(
    within(checks)
      .getAllByRole("listitem")
      .map((c) => c.textContent),
  ).toEqual([
    "Forge: OK https://gitlab.acme.com/api/v4 answers",
    "App: failed the forge doesn't accept client ID app-9: check “Application ID”",
  ]);
  await user.type(field("Application ID"), "9");
  expect(screen.queryByRole("list", { name: "Connection test" })).toBeNull();
  expect(sent(s, "PATCH /api/admin/forges/acme")).toEqual([]);
});

// The bar stays in view, however far up or down the form is.
test("what the buttons answer is in the bar with them", async () => {
  const s = serve({ ...acme });
  const user = open("/admin/edit/acme");
  await user.click(await screen.findByRole("button", { name: "Test connection" }));
  const bar = button("Save changes").closest(".form-actions");
  expect(bar?.contains(await screen.findByRole("list", { name: "Connection test" }))).toBe(true);
  s.refuse["PATCH /api/admin/forges/acme"] = "--name is required";
  await user.type(field("Name"), "!");
  await user.click(button("Save changes"));
  expect(bar?.contains(await screen.findByRole("alert"))).toBe(true);
});

test("signing everyone out says how many that was", async () => {
  const s = serve({ ...acme });
  const user = open("/admin/edit/acme");
  await user.click(await screen.findByRole("button", { name: "Sign everyone out" }));
  await screen.findByText("Signed out of 5 sessions.");
  expect(sent(s, "DELETE /api/admin/forges/acme/sessions")).toHaveLength(1);
  await retype(user, "Address", "acme-2"); // none left to end
  await screen.findByText("Old links to /acme stop working, and everyone on it signs in again.");
});

test("removing says what goes at that moment, waits for the address, and leads to the list", async () => {
  const s = serve({ ...acme }, { ...acme, slug: "partners", name: "Partners" });
  const user = open("/admin/edit/acme");
  const first = await screen.findByRole("button", { name: "Remove forge…" });
  Object.assign(s.forges[0], { datasets: 4, answers: 1 }); // since the page loaded
  await user.click(first);
  await screen.findByText("This deletes 4 datasets, 1 answer and 5 sessions. There's no way back.");
  expect(document.activeElement).toBe(field("Type acme to confirm"));
  const remove = button("Remove acme for good");
  await user.type(field("Type acme to confirm"), "Acme");
  expect(remove.disabled).toBe(true);
  await retype(user, "Type acme to confirm", "acme");
  await user.click(remove);
  await screen.findByRole("heading", { name: "Forges" });
  await screen.findByText("Partners");
  expect(screen.queryByText("Acme GitLab")).toBeNull();
  expect(sent(s, "DELETE /api/admin/forges/acme")).toHaveLength(1);
});
