import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { Config } from "../config";
import SignIn from "./SignIn";

let cfg: Config;
vi.mock("../config", () => ({ getConfig: async () => cfg }));

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

beforeEach(() => {
  cfg = { forge: "gitlab", forge_url: "https://gitlab.example.com", client_id: "", token_login: true };
  sessionStorage.setItem("pullabel.return_to", "/datasets/abc");
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

function show() {
  render(
    <MemoryRouter initialEntries={["/signin"]}>
      <Routes>
        <Route path="/signin" element={<SignIn />} />
        <Route path="/datasets/abc" element={<p>landed</p>} />
      </Routes>
    </MemoryRouter>,
  );
}

test("signs in with a pasted token and returns to the page", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json({ user: { id: 1, username: "alice", admin: false } })),
  );
  show();
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("Personal access token"), "glpat-1");
  await user.click(screen.getByRole("button", { name: "Sign in with token" }));
  await screen.findByText("landed");
});

test("links to GitLab's token page with read_api preselected", async () => {
  show();
  const link = await screen.findByRole("link", { name: /create a token/i });
  const u = new URL(link.getAttribute("href")!);
  expect(u.origin + u.pathname).toBe("https://gitlab.example.com/-/user_settings/personal_access_tokens");
  expect(u.searchParams.get("scopes")).toBe("read_api");
});

test("explains a token that can do more than read", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json({ error: "token_scope" }, 403)),
  );
  show();
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("Personal access token"), "glpat-api");
  await user.click(screen.getByRole("button", { name: "Sign in with token" }));
  await screen.findByText(/only the read_api scope/);
  expect((screen.getByLabelText("Personal access token") as HTMLInputElement).value).toBe("");
});

test("offers the OAuth button only when an OAuth app is configured", async () => {
  show();
  await screen.findByLabelText("Personal access token");
  expect(screen.queryByRole("button", { name: "Sign in with GitLab" })).toBeNull();
  cleanup();
  cfg = { ...cfg, client_id: "client-1" };
  show();
  await screen.findByRole("button", { name: "Sign in with GitLab" });
  expect(screen.getByText(/or paste a personal access token/i)).toBeTruthy();
});

test("on GitHub, sign-in shows a code to approve on GitHub, then signs in by itself", async () => {
  cfg = { forge: "github", forge_url: "https://github.com", api_url: "https://api.github.com", client_id: "Iv1.app", token_login: false };
  let approved = false;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      if (url === "/api/forge/device")
        return json({
          device_code: "dev123",
          user_code: "WDJB-MJHT",
          verification_uri: "https://github.com/login/device",
          expires_in: 900,
          interval: 0,
        });
      if (url === "/api/forge/device/token")
        return approved ? json({ access_token: "ghu_a" }) : json({ status: "pending", interval: 0 }, 202);
      if (url === "/api/session") return json({ user: { id: 1, username: "octo", admin: false } });
      throw new Error(url);
    }),
  );
  show();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Sign in with GitHub" }));
  expect(await screen.findByText("WDJB-MJHT")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Open GitHub to approve" }).getAttribute("href")).toBe("https://github.com/login/device");
  // Without token sign-in, there's no token form.
  expect(screen.queryByLabelText("Personal access token")).toBeNull();
  approved = true;
  expect(await screen.findByText("landed", {}, { timeout: 4000 })).toBeTruthy();
  expect(sessionStorage.getItem("pullabel.forge_token")).toBe("ghu_a");
});

test("on GitHub with token sign-in, the token form asks for a fine-grained read-only token", async () => {
  cfg = { forge: "github", forge_url: "https://github.com", api_url: "https://api.github.com", client_id: "", token_login: true };
  show();
  expect(await screen.findByPlaceholderText("github_pat_…")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Create a token on GitHub" }).getAttribute("href")).toBe(
    "https://github.com/settings/personal-access-tokens/new",
  );
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json({ error: "token_scope" }, 403)),
  );
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Personal access token"), "ghp_classic");
  await user.click(screen.getByRole("button", { name: "Sign in with token" }));
  expect(await screen.findByText(/classic token, which can't read private repositories/)).toBeTruthy();
});

test("on Gitea, the token form asks for read scopes and links to Gitea's token page", async () => {
  cfg = {
    forge: "gitea",
    forge_url: "https://gitea.example.com",
    api_url: "https://gitea.example.com/api/v1",
    client_id: "",
    token_login: true,
  };
  show();
  await screen.findByLabelText("Personal access token");
  expect(screen.getByRole("link", { name: "Create a token on Gitea" }).getAttribute("href")).toBe(
    "https://gitea.example.com/user/settings/applications",
  );
  expect(screen.getByText(/read access to repository, organization and user/)).toBeTruthy();
});

test("on Forgejo, a token that can write is explained, and no app sign-in is offered", async () => {
  cfg = { forge: "forgejo", forge_url: "https://codeberg.org", api_url: "https://codeberg.org/api/v1", client_id: "", token_login: true };
  show();
  await screen.findByLabelText("Personal access token");
  expect(screen.queryByRole("button", { name: /Sign in with Forgejo/ })).toBeNull();
  expect(screen.getByRole("link", { name: "Create a token on Forgejo" }).getAttribute("href")).toBe(
    "https://codeberg.org/user/settings/applications",
  );
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json({ error: "token_scope" }, 403)),
  );
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Personal access token"), "eyJ.a.b");
  await user.click(screen.getByRole("button", { name: "Sign in with token" }));
  expect(await screen.findByText(/personal access token with read access only/)).toBeTruthy();
});

test("on GitHub, an app without device flow says what to fix", async () => {
  cfg = { forge: "github", forge_url: "https://github.com", api_url: "https://api.github.com", client_id: "Iv1.app", token_login: false };
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json({ error: "device_flow_disabled" }, 400)),
  );
  show();
  await userEvent.setup().click(await screen.findByRole("button", { name: "Sign in with GitHub" }));
  expect(await screen.findByText(/Enable Device Flow/)).toBeTruthy();
});
