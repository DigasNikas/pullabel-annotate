import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { useEffect } from "react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { SignedIn } from "./App";
import { getProject } from "./gitlab";

const startLogin = vi.fn(async () => {});
vi.mock("./oauth", async (orig) => ({ ...(await orig<typeof import("./oauth")>()), startLogin: (...a: unknown[]) => startLogin(...(a as [])) }));
vi.mock("./config", () => ({
  getConfig: async () => ({ forge: "gitlab", forge_url: "https://gitlab.example.com", client_id: "c" }),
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
