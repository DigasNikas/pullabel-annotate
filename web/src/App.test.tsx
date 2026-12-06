import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { useEffect } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import userEvent from "@testing-library/user-event";
import App, { SignedIn } from "./App";
import { api } from "./api";
import { getProject } from "./gitlab";

const startLogin = vi.fn(async () => {});
vi.mock("./oauth", async (orig) => ({ ...(await orig<typeof import("./oauth")>()), startLogin: (...a: unknown[]) => startLogin(...(a as [])) }));
vi.mock("./config", () => ({
  getConfig: async () => ({ forge: "gitlab", forge_url: "https://gitlab.example.com", client_id: "c", token_login: false }),
}));

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

beforeEach(() => {
  startLogin.mockClear();
  sessionStorage.setItem("pullabel.gitlab_token", "tok");
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

function Where() {
  return <output data-testid="where">{useLocation().pathname}</output>;
}

function CallsGitLab() {
  useEffect(() => {
    getProject(42).catch(() => {});
  }, []);
  return <p>page</p>;
}

test("redirects to sign-in when the server session is missing", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => json({ error: "unauthenticated" }, 401)));
  render(
    <MemoryRouter initialEntries={["/datasets/abc?x=1"]}>
      <SignedIn>
        <p>page</p>
      </SignedIn>
    </MemoryRouter>,
  );
  await waitFor(() => expect(startLogin).toHaveBeenCalled());
  expect((startLogin.mock.calls[0] as unknown[])[1]).toBe("/datasets/abc?x=1");
});

test("handles gitlab 401 by restarting login", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) =>
      url === "/api/me" ? json({ user: { id: 1, username: "alice", admin: false } }) : new Response("", { status: 401 }),
    ),
  );
  render(
    <MemoryRouter initialEntries={["/datasets/abc/label"]}>
      <SignedIn>
        <CallsGitLab />
      </SignedIn>
    </MemoryRouter>,
  );
  await screen.findByText("page");
  await waitFor(() => expect(startLogin).toHaveBeenCalled());
  expect((startLogin.mock.calls[0] as unknown[])[1]).toBe("/datasets/abc/label");
  expect(sessionStorage.getItem("pullabel.gitlab_token")).toBeNull();
});

function CallsGitLabTwice() {
  useEffect(() => {
    getProject(42).catch(() => {});
    getProject(43).catch(() => {});
  }, []);
  return <p>page</p>;
}

test("parallel gitlab 401s start sign-in only once", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) =>
      url === "/api/me" ? json({ user: { id: 1, username: "alice", admin: false } }) : new Response("", { status: 401 }),
    ),
  );
  render(
    <MemoryRouter initialEntries={["/x"]}>
      <SignedIn>
        <CallsGitLabTwice />
      </SignedIn>
    </MemoryRouter>,
  );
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
  let meCalls = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      if (url === "/api/me" && meCalls++ === 0) return json({ user: { id: 1, username: "alice", admin: false } });
      return json({ error: "unauthenticated" }, 401);
    }),
  );
  render(
    <MemoryRouter initialEntries={["/datasets/abc"]}>
      <SignedIn>
        <CallsPullabel />
      </SignedIn>
    </MemoryRouter>,
  );
  await screen.findByText("page");
  await waitFor(() => expect(startLogin).toHaveBeenCalled());
  expect((startLogin.mock.calls[0] as unknown[])[1]).toBe("/datasets/abc");
});

test("sign out ends the session, forgets the GitLab token and lands on the home page", async () => {
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    if (url === "/api/me") return json({ user: { id: 1, username: "alice", admin: false } });
    if (url === "/api/session" && init?.method === "DELETE") return new Response(null, { status: 204 });
    return json([]);
  });
  vi.stubGlobal("fetch", fetchMock);
  render(
    <MemoryRouter initialEntries={["/access"]}>
      <App />
      <Where />
    </MemoryRouter>,
  );
  await userEvent.setup().click(await screen.findByRole("button", { name: "Sign out" }));
  await screen.findByRole("button", { name: "Sign in with GitLab" });
  expect(screen.getByTestId("where").textContent).toBe("/");
  expect(fetchMock).toHaveBeenCalledWith("/api/session", expect.objectContaining({ method: "DELETE" }));
  expect(sessionStorage.getItem("pullabel.gitlab_token")).toBeNull();
  expect(startLogin).not.toHaveBeenCalled();
});

test("a tab with a session but no GitLab token goes straight to sign-in", async () => {
  sessionStorage.removeItem("pullabel.gitlab_token");
  vi.stubGlobal("fetch", vi.fn(async () => json({ user: { id: 1, username: "alice", admin: false } })));
  render(
    <MemoryRouter initialEntries={["/datasets/abc"]}>
      <SignedIn>
        <p>page</p>
      </SignedIn>
    </MemoryRouter>,
  );
  await waitFor(() => expect(startLogin).toHaveBeenCalled());
  expect((startLogin.mock.calls[0] as unknown[])[1]).toBe("/datasets/abc");
  expect(screen.queryByText("page")).toBeNull();
});

test("the header says which forge you're signed in to and links to your access", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => (url === "/api/me" ? json({ user: { id: 1, username: "alice", admin: false } }) : json([]))),
  );
  render(
    <MemoryRouter initialEntries={["/"]}>
      <SignedIn>
        <p>page</p>
      </SignedIn>
    </MemoryRouter>,
  );
  const link = await screen.findByRole("link", { name: /alice/ });
  expect(link.getAttribute("href")).toBe("/access");
  expect(link.textContent).toContain("gitlab.example.com");
});

test("a signed-out visitor at / sees the home page instead of being sent to GitLab", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => json({ error: "unauthenticated" }, 401)));
  render(
    <MemoryRouter initialEntries={["/"]}>
      <SignedIn>
        <p>page</p>
      </SignedIn>
    </MemoryRouter>,
  );
  const button = await screen.findByRole("button", { name: "Sign in with GitLab" });
  expect(screen.getByRole("heading", { level: 1 })).toBeTruthy();
  // It pitches running Pullabel yourself, and that all it needs is read-only GitLab access.
  expect(screen.getByRole("link", { name: "Run it yourself" }).getAttribute("href")).toBe("#self-host");
  expect(screen.getByRole("heading", { name: /Run it yourself/ })).toBeTruthy();
  expect(screen.getAllByText(/read-only/i).length).toBeGreaterThan(0);
  expect(screen.queryByText("page")).toBeNull();
  expect(startLogin).not.toHaveBeenCalled();
  await userEvent.setup().click(button);
  expect((startLogin.mock.calls[0] as unknown[])[1]).toBe("/");
});
