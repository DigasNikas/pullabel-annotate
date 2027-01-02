import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { useEffect, type ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import userEvent from "@testing-library/user-event";
import App, { SignedIn } from "./App";
import { api } from "./api";
import { getProject } from "./forge";
import { serveUnder, testConfig } from "./test-helpers";

const startLogin = vi.fn(async () => {});
vi.mock("./oauth", async (orig) => ({
  ...(await orig<typeof import("./oauth")>()),
  startLogin: (...a: unknown[]) => startLogin(...(a as [])),
}));
vi.mock("./config", () => ({ getConfig: async () => testConfig() }));

const TOKEN = "pullabel.forge_token.f1";
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const alice = { user: { id: 1, username: "alice", admin: false } };
const forge = (slug: string, name: string, host: string) => ({ slug, name, kind: "gitlab", host });

const unauthenticated = () => json({ error: "unauthenticated" }, 401);

// answer stubs the network: an address in answers gets that, as JSON. The
// server and the forge answer 401 to the rest, unless the test says otherwise.
function answer(answers: Record<string, unknown>, otherwise = unauthenticated) {
  const fn = vi.fn(async (url: string, _init?: RequestInit) => (url in answers ? json(answers[url]) : otherwise()));
  vi.stubGlobal("fetch", fn);
  return fn;
}

beforeEach(() => {
  serveUnder("/acme");
  startLogin.mockClear();
  sessionStorage.setItem(TOKEN, "tok");
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  sessionStorage.clear();
});

// The path in the app, without the forge's.
function Where() {
  return <output data-testid="where">{useLocation().pathname}</output>;
}

function show(path: string, children: ReactNode) {
  render(<MemoryRouter initialEntries={[path]}>{children}</MemoryRouter>);
}

function signedIn(path: string, page: ReactNode = <p>page</p>) {
  show(path, <SignedIn>{page}</SignedIn>);
}

// Where sign-in was told to come back to.
const returnTo = () => (startLogin.mock.calls[0] as unknown[])[1];

function CallsGitLab() {
  useEffect(() => {
    getProject(42).catch(() => {});
  }, []);
  return <p>page</p>;
}

test.each(["/datasets/abc?x=1", "/"])("without a session, %s goes to sign-in and comes back", async (path) => {
  answer({});
  signedIn(path);
  await waitFor(() => expect(startLogin).toHaveBeenCalled());
  expect(returnTo()).toBe(path);
  expect(screen.queryByText("page")).toBeNull();
});

test("handles gitlab 401 by restarting login", async () => {
  answer({ "/acme/api/me": alice, "/api/forges": [] });
  signedIn("/datasets/abc/label", <CallsGitLab />);
  await screen.findByText("page");
  await waitFor(() => expect(startLogin).toHaveBeenCalled());
  expect(returnTo()).toBe("/datasets/abc/label");
  expect(sessionStorage.getItem(TOKEN)).toBeNull();
});

function CallsGitLabTwice() {
  useEffect(() => {
    getProject(42).catch(() => {});
    getProject(43).catch(() => {});
  }, []);
  return <p>page</p>;
}

test("parallel gitlab 401s start sign-in only once", async () => {
  answer({ "/acme/api/me": alice, "/api/forges": [] });
  signedIn("/x", <CallsGitLabTwice />);
  await waitFor(() => expect(startLogin).toHaveBeenCalled());
  await new Promise((r) => setTimeout(r, 20));
  expect(startLogin).toHaveBeenCalledTimes(1);
});

function CallsPullabel() {
  useEffect(() => {
    api.get("/api/datasets").catch(() => {});
  }, []);
  return <p>page</p>;
}

test("an expired Pullabel session mid-page restarts sign-in", async () => {
  answer({ "/acme/api/me": alice, "/api/forges": [] });
  signedIn("/datasets/abc", <CallsPullabel />);
  await screen.findByText("page");
  await waitFor(() => expect(startLogin).toHaveBeenCalled());
  expect(returnTo()).toBe("/datasets/abc");
});

test("sign out ends the session, revokes and forgets the GitLab token and lands on the sign-in page", async () => {
  sessionStorage.setItem("pullabel.forge_signed_in.f1", "1");
  const fetchMock = answer({ "/acme/api/me": alice }, () => json([]));
  show(
    "/access",
    <>
      <App />
      <Where />
    </>,
  );
  await userEvent.setup().click(await screen.findByRole("button", { name: "Sign out" }));
  // It waits for a click: on a GitLab that trusts Pullabel, starting sign-in
  // would sign the person straight back in.
  await screen.findByRole("button", { name: "Sign in with GitLab" });
  expect(screen.getByTestId("where").textContent).toBe("/signin");
  expect(fetchMock).toHaveBeenCalledWith("/acme/api/session", expect.objectContaining({ method: "DELETE" }));
  expect(fetchMock).toHaveBeenCalledWith("https://gitlab.example.com/oauth/revoke", expect.objectContaining({ method: "POST" }));
  expect(sessionStorage.getItem(TOKEN)).toBeNull();
  expect(startLogin).not.toHaveBeenCalled();
});

test("a request cut short by signing out doesn't sign you back in", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "/acme/api/me") return json(alice);
      if (url === "/acme/api/datasets") return unauthenticated();
      // Still on its way when the session ends.
      if (init?.method === "DELETE") await api.get("/api/datasets").catch(() => {});
      return json([]);
    }),
  );
  show("/access", <App />);
  await userEvent.setup().click(await screen.findByRole("button", { name: "Sign out" }));
  await screen.findByRole("button", { name: "Sign in with GitLab" });
  expect(startLogin).not.toHaveBeenCalled();
});

test("a tab with a session but no GitLab token goes straight to sign-in", async () => {
  sessionStorage.removeItem(TOKEN);
  answer({ "/acme/api/me": alice, "/api/forges": [] });
  signedIn("/datasets/abc");
  await waitFor(() => expect(startLogin).toHaveBeenCalled());
  expect(returnTo()).toBe("/datasets/abc");
  expect(screen.queryByText("page")).toBeNull();
});

test("the header says who you are, on which forge, and links to your access", async () => {
  answer({ "/acme/api/me": alice, "/api/forges": [forge("acme", "Acme GitLab", "gitlab.example.com")] });
  signedIn("/");
  const link = await screen.findByRole("link", { name: /alice/ });
  expect(link.getAttribute("href")).toBe("/access");
  expect(link.textContent).toContain("gitlab.example.com");
  // Its name isn't a link: there's no other to go to.
  expect(screen.getByText("Acme GitLab").closest("a")).toBeNull();
});

test("with more than one forge, the header's forge leads to the list of them", async () => {
  answer({
    "/acme/api/me": alice,
    "/api/forges": [forge("acme", "Acme GitLab", "gitlab.example.com"), forge("partners", "Partners", "gitlab.com")],
  });
  signedIn("/");
  // The list, even for someone with a session here: / alone goes to a forge
  // when there's one.
  expect((await screen.findByRole("link", { name: "Acme GitLab" })).getAttribute("href")).toBe("/?choose");
});

test("the header manages without the list of forges", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => (url === "/acme/api/me" ? json(alice) : new Response("database unavailable", { status: 503 }))),
  );
  signedIn("/");
  expect((await screen.findByText("Acme GitLab")).closest("a")).toBeNull();
  await screen.findByText("page");
});

test("an address with no page says so, and leads back", async () => {
  answer({ "/acme/api/me": alice, "/api/forges": [] });
  show("/datasets/abc", <App />);
  await screen.findByRole("heading", { name: "There's no page here" });
  expect(screen.getByRole("link", { name: "← Datasets" }).getAttribute("href")).toBe("/");
});

test.each(["edit", "label", "mine", "progress"])("the %s page of a dataset that's gone, or isn't yours, says so", async (page) => {
  answer({ "/acme/api/me": alice, "/api/forges": [] }, () => json({ error: "not_found" }, 404));
  show(`/datasets/gone/${page}`, <App />);
  await screen.findByText(/There's no such dataset, or you don't have access to it\./);
  expect(screen.queryByText(/404|not_found/)).toBeNull();
  // And no form for a dataset there isn't.
  expect(screen.queryByRole("button", { name: "Save changes" })).toBeNull();
});

// At the root, the page is no forge's.

test("the root lists the forges, each with its host and a link to its address", async () => {
  serveUnder("");
  answer({ "/api/forges": [forge("internal", "Internal", "gitlab.acme.example:8443"), forge("partners", "Partners", "gitlab.com")] });
  show("/", <App />);
  const links = await screen.findAllByRole("link");
  expect(links.map((a) => [a.getAttribute("href"), a.textContent])).toEqual([
    ["/internal/", expect.stringMatching(/^Internal.*gitlab\.acme\.example:8443$/)],
    ["/partners/", expect.stringMatching(/^Partners.*gitlab\.com$/)],
  ]);
});

test("the root says what to do when there are no forges", async () => {
  serveUnder("", "npx pullabel-annotate");
  answer({ "/api/forges": [] });
  show("/", <App />);
  const text = await screen.findByText(/No forge is set up yet/);
  expect(text.textContent).toBe("No forge is set up yet. Whoever runs this server can add one with: npx pullabel-annotate forge add");
  expect(screen.queryByRole("list")).toBeNull();
});

test("the root says so when the forges can't be listed", async () => {
  serveUnder("");
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response("database unavailable", { status: 503 })),
  );
  show("/", <App />);
  await screen.findByText(/Couldn't load the forges/);
  expect(screen.queryByText(/No forge is set up/)).toBeNull();
});

test.each([
  ["/acme", "/acme/callback?code=1&state=2"],
  ["/a-1", "/a-1/callback?code=1&state=2"],
  // Nobody started signing in here, or the value isn't one the app writes:
  // never an address from elsewhere.
  [null, "/"],
  ["", "/"],
  ["//evil.example", "/"],
  ["/acme/../api", "/"],
  ["/acme\n//evil.example", "/"],
  ["https://evil.example/acme", "/"],
])("a sign-in that comes back to the root, started from %j, goes on to %s", async (from, to) => {
  serveUnder("");
  if (from !== null) sessionStorage.setItem("pullabel.signin_base", from);
  const replace = vi.fn();
  vi.stubGlobal("location", { ...window.location, replace });
  const fetchMock = answer({});
  show("/callback?code=1&state=2", <App />);
  await waitFor(() => expect(replace).toHaveBeenCalled());
  expect(replace.mock.calls[0]).toEqual([to]);
  expect(fetchMock).not.toHaveBeenCalled();
});

test("the public website is the home page alone, and asks no server for anything", async () => {
  serveUnder("");
  vi.stubEnv("VITE_WEBSITE", "1");
  const fetchMock = answer({});
  show("/", <App />);
  expect(screen.getByRole("heading", { level: 1 })).toBeTruthy();
  // Which forges it works with.
  const forges = screen.getByRole("list", { name: "Forges" });
  expect(forges.textContent).toMatch(/GitLab\.com/);
  expect(forges.textContent).toMatch(/Self-managed GitLab/);
  expect(forges.textContent).toMatch(/GitHub\.com/);
  expect(forges.textContent).toMatch(/GitHub Enterprise Server/);
  // Links to the source live in the footer only.
  const repoLinks = screen.getAllByRole("link").filter((a) => a.getAttribute("href")?.includes("DigasNikas/pullabel-annotate"));
  expect(repoLinks).toHaveLength(1);
  expect(repoLinks[0].closest("footer")).toBeTruthy();
  expect(repoLinks[0].getAttribute("aria-label")).toBe("Pullabel Annotate source code");
  // It pitches running Pullabel yourself, and that all it needs is read-only GitLab access.
  expect(screen.getByRole("link", { name: "Run it yourself" }).getAttribute("href")).toBe("#self-host");
  expect(screen.getByRole("heading", { name: /Run it yourself/ })).toBeTruthy();
  expect(screen.getAllByText(/read-only/i).length).toBeGreaterThan(0);
  // There's nothing here to sign in to.
  expect(screen.queryByRole("button", { name: /Sign in/ })).toBeNull();
  await new Promise((r) => setTimeout(r, 20));
  expect(fetchMock).not.toHaveBeenCalled();
});

// A link from before 0.7.0 lacks the forge, so it ends up here.
test("an address that's no forge's says so, with a way on", async () => {
  serveUnder("");
  show("/datasets/abc/label", <App />);
  await screen.findByRole("heading", { name: "There's no page here" });
  expect(screen.getByRole("link", { name: "Go to the start page" }).getAttribute("href")).toBe("/");
});
