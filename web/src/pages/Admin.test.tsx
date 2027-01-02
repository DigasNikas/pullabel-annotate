import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { StrictMode } from "react";
import { BrowserRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import App from "../App";
import { serveUnder } from "../test-helpers";

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

const forge = (slug: string, name: string, url: string) => ({
  slug,
  name,
  kind: "gitlab",
  url,
  client_id: "app-1",
  token_login: false,
  allowed_groups: ["acme"],
  admins: [],
  address: `https://pullabel.example.com/${slug}/`,
});
const acme = forge("acme", "Acme GitLab", "https://gitlab.acme.com:8443/git");
const partners = forge("partners", "Partners", "https://gitlab.com");

// serve stands for the server: links are those nobody has opened yet. It notes
// each request, and the address the browser was at.
function serve({ links = [] as string[], signedIn = false, forges = [] as unknown[] }) {
  const s = { links, signedIn, forges, asked: [] as string[], refuse: undefined as Response | undefined };
  vi.stubGlobal("fetch", async (path: string, init: RequestInit = {}) => {
    const ask = `${init.method} ${path}`;
    s.asked.push(`${ask} from ${location.pathname}${location.hash}`);
    if (s.refuse && init.method !== "GET") return s.refuse;
    if (ask === "POST /api/admin/session") {
      const { token } = JSON.parse(String(init.body));
      if (!s.links.includes(token)) return json({ error: "unauthenticated" }, 401);
      s.links = s.links.filter((l) => l !== token);
      s.signedIn = true;
      return new Response(null, { status: 204 });
    }
    if (!s.signedIn) return json({ error: "unauthenticated" }, 401);
    if (ask === "DELETE /api/admin/session") {
      s.signedIn = false;
      return new Response(null, { status: 204 });
    }
    return ask === "GET /api/admin/forges" ? json({ forges: s.forges }) : json({ error: "not_found" }, 404);
  });
  return s;
}

// open opens an address as main.tsx does, so what's after the # is the browser's.
function open(address: string) {
  history.replaceState(null, "", address);
  render(
    <StrictMode>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </StrictMode>,
  );
}

const posts = (asked: string[]) => asked.filter((a) => a.startsWith("POST"));
const howTo =
  "The forges people sign in with are set up here, by whoever runs this server. Run this where it runs, and open the link it prints: npx pullabel-annotate admin";
const main = () => screen.getByRole("main").textContent;

beforeEach(() => serveUnder("", "npx pullabel-annotate"));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, "", "/");
});

test("a link signs in, once, and is out of the address before it's used", async () => {
  const s = serve({ links: ["t0ken"], forges: [acme] });
  open("/admin#t0ken");
  await screen.findByRole("heading", { name: "Forges" });
  expect(posts(s.asked)).toEqual(["POST /api/admin/session from /admin"]);
  expect(location.hash).toBe("");
  expect(screen.getByText("Acme GitLab")).toBeTruthy();
});

// A double click, a reload, a link that's still in the browser's history.
test("a used link shows the forges all the same to whoever is signed in", async () => {
  serve({ signedIn: true, forges: [acme] });
  open("/admin#used");
  await screen.findByText("Acme GitLab");
  expect(main()).not.toMatch(/has been used/);
  expect(screen.queryByRole("alert")).toBeNull();
});

test("a used link says so to anyone else, and how to make another", async () => {
  serve({});
  open("/admin#used");
  await screen.findByRole("heading", { name: "Admin" });
  expect(main()).toContain(`That link has been used, or is more than 10 minutes old. ${howTo}`);
  expect(screen.queryByRole("button", { name: "Sign out" })).toBeNull();
});

test("without a link or a session, the page says how to get in", async () => {
  const s = serve({});
  open("/admin");
  await screen.findByRole("heading", { name: "Admin" });
  expect(main()).toContain(howTo);
  expect(main()).not.toMatch(/That link/);
  expect(posts(s.asked)).toEqual([]);
});

test("a link opened in the tab that said so signs in there", async () => {
  const s = serve({ links: ["first", "second"], forges: [acme] });
  open("/admin#first");
  await userEvent.setup().click(await screen.findByRole("button", { name: "Sign out" }));
  await screen.findByRole("heading", { name: "Admin" });
  // The same one again, then a new one: only what's after the # changes.
  act(() => void (location.hash = "#first"));
  await waitFor(() => expect(main()).toMatch(/That link has been used/));
  act(() => void (location.hash = "#second"));
  await screen.findByText("Acme GitLab");
  expect(posts(s.asked)).toHaveLength(3);
});

// The link isn't used up then, so the page mustn't say it is.
test("at an address the server doesn't take requests from, the page says which one it does", async () => {
  const sentence = "this server only accepts requests from https://pullabel.example.com; open the app there";
  const s = serve({ links: ["t0ken"] });
  s.refuse = json({ error: sentence }, 403);
  open("/admin#t0ken");
  await screen.findByText(sentence);
  expect(main()).not.toMatch(/has been used|403/);
});

test("sign out ends the session and shows how to get in", async () => {
  const s = serve({ signedIn: true, forges: [acme] });
  open("/admin");
  await userEvent.setup().click(await screen.findByRole("button", { name: "Sign out" }));
  await screen.findByRole("heading", { name: "Admin" });
  expect(s.asked.at(-1)).toBe("DELETE /api/admin/session from /admin");
  expect(main()).toContain(howTo);
  expect(main()).not.toMatch(/Acme GitLab|That link/);
});

test("sign out that doesn't work says so, and leaves the page", async () => {
  const s = serve({ signedIn: true, forges: [acme] });
  open("/admin");
  const button = await screen.findByRole("button", { name: "Sign out" });
  s.refuse = json({ error: "internal" }, 500);
  await userEvent.setup().click(button);
  expect((await screen.findByRole("alert")).textContent).toBe("Something went wrong on the server. Its log says what.");
  expect(screen.getByText("Acme GitLab")).toBeTruthy();
});

test("the forges are listed with their host, their address, and a way to change them", async () => {
  serve({ signedIn: true, forges: [acme, partners] });
  open("/admin");
  const rows = await screen.findAllByRole("listitem");
  expect(rows.map((r) => r.textContent)).toEqual([
    expect.stringMatching(/Acme GitLab.*gitlab\.acme\.com:8443.*https:\/\/pullabel\.example\.com\/acme\//),
    expect.stringMatching(/Partners.*gitlab\.com.*https:\/\/pullabel\.example\.com\/partners\//),
  ]);
  const links = (row: HTMLElement) =>
    within(row)
      .getAllByRole("link")
      .map((a) => a.getAttribute("href"));
  expect(links(rows[0])).toEqual(["https://pullabel.example.com/acme/", "/admin/edit/acme"]);
  expect(links(rows[1])).toEqual(["https://pullabel.example.com/partners/", "/admin/edit/partners"]);
  expect(screen.getByRole("link", { name: "Edit Partners" })).toBeTruthy();
  expect(screen.getByRole("link", { name: "+ Add forge" }).getAttribute("href")).toBe("/admin/new");
});

test("with no forges, the page says what to add", async () => {
  serve({ signedIn: true });
  open("/admin");
  await screen.findByRole("heading", { name: "No forges yet" });
  expect(screen.getByText("Add the GitLab, GitHub, Gitea or Forgejo that people sign in with.")).toBeTruthy();
  expect(screen.getByRole("link", { name: "+ Add forge" }).getAttribute("href")).toBe("/admin/new");
});

test("the page says so when the forges can't be loaded", async () => {
  vi.stubGlobal("fetch", async () => json({ error: "internal" }, 500));
  open("/admin");
  await screen.findByText("Couldn't load the forges: Something went wrong on the server. Its log says what.");
});

test("the header says where you are, and leaves the start page to the server", async () => {
  serve({ signedIn: true });
  open("/admin/nothing-here"); // the list is the only page to fall back on
  await screen.findByRole("heading", { name: "Forges" });
  const header = within(screen.getByRole("banner"));
  expect(header.getByText("Admin")).toBeTruthy();
  const start = header.getByRole("link", { name: "Pullabel Annotate" });
  expect(start.getAttribute("href")).toBe("/");
  // A plain link: the router would show a page for /, where the server may
  // redirect.
  const followed = vi.fn((e: Event) => e.preventDefault());
  start.addEventListener("click", followed);
  await userEvent.setup().click(start);
  expect(followed).toHaveBeenCalledTimes(1);
  expect(location.pathname).toBe("/admin");
});
