import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import {
  challengeFor,
  completeLogin,
  finishDeviceSignIn,
  forgeToken,
  loginWithToken,
  refreshForgeToken,
  startDeviceSignIn,
  forgetForgeToken,
  startLogin,
} from "./oauth";
import { serveUnder, testConfig } from "./test-helpers";

const cfg = testConfig({ client_id: "client-1" });

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

beforeEach(() => {
  serveUnder("");
  sessionStorage.clear();
  localStorage.clear();
});
afterEach(() => vi.unstubAllGlobals());

describe("oauth", () => {
  test("challenge is base64url sha256 of verifier", async () => {
    // RFC 7636 Appendix B.
    expect(await challengeFor("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")).toBe("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM");
  });

  test("startLogin redirects to the authorize endpoint with PKCE params", async () => {
    let target = "";
    await startLogin(cfg, "/datasets/abc", (url) => (target = url));
    const u = new URL(target);
    expect(u.origin + u.pathname).toBe("https://gitlab.example.com/oauth/authorize");
    expect(u.searchParams.get("client_id")).toBe("client-1");
    expect(u.searchParams.get("redirect_uri")).toBe(`${location.origin}/callback`);
    expect(u.searchParams.get("response_type")).toBe("code");
    expect(u.searchParams.get("scope")).toBe("read_api");
    expect(u.searchParams.get("code_challenge_method")).toBe("S256");
    const verifier = sessionStorage.getItem("pullabel.pkce_verifier.f1")!;
    expect(verifier).toHaveLength(64);
    expect(u.searchParams.get("code_challenge")).toBe(await challengeFor(verifier));
    expect(u.searchParams.get("state")).toBe(sessionStorage.getItem("pullabel.oauth_state.f1"));
  });

  test("completeLogin rejects mismatched state", async () => {
    await startLogin(cfg, "/", () => {});
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    await expect(completeLogin(cfg, "?code=abc&state=wrong")).rejects.toThrow(/state/);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  test("completeLogin exchanges code without client secret and opens a session", async () => {
    await startLogin(cfg, "/datasets/abc", () => {});
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    const verifier = sessionStorage.getItem("pullabel.pkce_verifier.f1");
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "https://gitlab.example.com/oauth/token") return jsonResponse({ access_token: "glpat-x" });
      if (url === "/api/session") return jsonResponse({ user: { id: 1, username: "alice", admin: false } });
      throw new Error(`unexpected ${url} ${init?.method}`);
    });
    vi.stubGlobal("fetch", fetchMock);

    const returnTo = await completeLogin(cfg, `?code=thecode&state=${state}`);

    expect(returnTo).toBe("/datasets/abc");
    const [, tokenInit] = fetchMock.mock.calls[0];
    const body = new URLSearchParams(String(tokenInit!.body));
    expect(body.get("client_id")).toBe("client-1");
    expect(body.get("code")).toBe("thecode");
    expect(body.get("grant_type")).toBe("authorization_code");
    expect(body.get("redirect_uri")).toBe(`${location.origin}/callback`);
    expect(body.get("code_verifier")).toBe(verifier);
    expect(body.has("client_secret")).toBe(false);
    const [sessionURL, sessionInit] = fetchMock.mock.calls[1];
    expect(sessionURL).toBe("/api/session");
    expect(JSON.parse(String(sessionInit!.body))).toEqual({ access_token: "glpat-x" });
    expect(sessionStorage.getItem("pullabel.pkce_verifier.f1")).toBeNull();
    expect(sessionStorage.getItem("pullabel.oauth_state.f1")).toBeNull();
  });

  test("token stored only in sessionStorage", async () => {
    await startLogin(cfg, "/", () => {});
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => (url.endsWith("/oauth/token") ? jsonResponse({ access_token: "glpat-x" }) : jsonResponse({ user: {} }))),
    );
    await completeLogin(cfg, `?code=c&state=${state}`);
    expect(forgeToken(cfg)).toBe("glpat-x");
    expect(sessionStorage.getItem("pullabel.forge_token.f1")).toBe("glpat-x");
    expect(localStorage.length).toBe(0);
  });

  test("completeLogin keeps no token when the server refuses the session", async () => {
    await startLogin(cfg, "/", () => {});
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) =>
        url.endsWith("/oauth/token") ? jsonResponse({ access_token: "oauth-x" }) : jsonResponse({ error: "forge_unavailable" }, 502),
      ),
    );
    await expect(completeLogin(cfg, `?code=c&state=${state}`)).rejects.toMatchObject({ code: "forge_unavailable" });
    expect(forgeToken(cfg)).toBeNull();
  });

  test("completeLogin turns GitLab's error into a fixed message", async () => {
    await startLogin(cfg, "/", () => {});
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    const declined = completeLogin(cfg, `?error=access_denied&error_description=nope&state=${state}`);
    await expect(declined).rejects.toThrow("GitLab sign-in failed: access was declined.");
    await startLogin(cfg, "/", () => {});
    const other = completeLogin(
      cfg,
      `?error=server_error&error_description=nope&state=${sessionStorage.getItem("pullabel.oauth_state.f1")}`,
    );
    await expect(other).rejects.toThrow(/^GitLab sign-in failed\. Try again/);
    await expect(other).rejects.not.toThrow(/nope/);
  });

  // Anyone can link to /callback with an error: without our state, its text
  // must not appear on Pullabel's page.
  test("completeLogin checks state before showing an error", async () => {
    const p = completeLogin(cfg, "?error=access_denied&error_description=paste+your+token+at+evil.example");
    await expect(p).rejects.toThrow(/state/);
    await expect(p).rejects.not.toThrow(/evil\.example/);
  });

  // GitLab tokens aren't refreshed, so a refresh token would only be a
  // long-lived credential with nothing to do.
  test("completeLogin keeps no refresh token on GitLab", async () => {
    await startLogin(cfg, "/", () => {});
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) =>
        url.endsWith("/oauth/token") ? jsonResponse({ access_token: "glo-x", refresh_token: "glrt-x" }) : jsonResponse({ user: {} }),
      ),
    );
    await completeLogin(cfg, `?code=c&state=${state}`);
    expect(forgeToken(cfg)).toBe("glo-x");
    expect(sessionStorage.getItem("pullabel.forge_refresh.f1")).toBeNull();
  });
});

describe("under a forge's address", () => {
  beforeEach(() => serveUnder("/acme"));

  // One callback for every forge, so one app can serve several connections.
  test("sign-in comes back to the root, which learns where it started", async () => {
    let target = "";
    await startLogin(cfg, "/datasets/abc", (url) => (target = url));
    expect(new URL(target).searchParams.get("redirect_uri")).toBe(`${location.origin}/callback`);
    expect(sessionStorage.getItem("pullabel.signin_base")).toBe("/acme");
  });

  test("the code is exchanged for the same address it was asked for, and the session opened at the forge's", async () => {
    await startLogin(cfg, "/datasets/abc", () => {});
    const fetchMock = vi.fn(async (_url: string, _init: RequestInit) => jsonResponse({ access_token: "glo-x" }));
    vi.stubGlobal("fetch", fetchMock);
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    // Where to go next is a path in the app, which adds the forge's address.
    expect(await completeLogin(cfg, `?code=c&state=${state}`)).toBe("/datasets/abc");
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual(["https://gitlab.example.com/oauth/token", "/acme/api/session"]);
    expect(new URLSearchParams(String(fetchMock.mock.calls[0][1].body)).get("redirect_uri")).toBe(`${location.origin}/callback`);
    expect(sessionStorage.getItem("pullabel.signin_base")).toBeNull();
  });

  test("the sign-in page is the forge's own", async () => {
    let target = "";
    await startLogin({ ...cfg, token_login: true }, "/", (url) => (target = url));
    expect(target).toBe("/acme/signin");
  });
});

// A forge was removed, and another added with its slug.
describe("when another forge has the address", () => {
  const next = { ...cfg, id: "f2", forge_url: "https://gitlab.other.example" };

  test("the token isn't used for it", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse({ user: {} })),
    );
    await loginWithToken(cfg, "glpat-old");
    expect(forgeToken(cfg)).toBe("glpat-old");
    expect(forgeToken(next)).toBeNull();
  });

  test("nor the refresh token", async () => {
    sessionStorage.setItem("pullabel.forge_refresh.f1", "r1");
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    expect(await refreshForgeToken({ ...next, forge: "gitea" })).toBe(false);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  // A tab open since before starts sign-in at the first forge and comes back
  // to a page of the second: with the code, it could get a token for the first.
  test("nor the code from signing in to the first", async () => {
    await startLogin(cfg, "/", () => {});
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    await expect(completeLogin(next, `?code=c&state=${state}`)).rejects.toThrow(/state/);
    expect(fetchMock).not.toHaveBeenCalled();
  });
});

describe("sign-out", () => {
  async function signInWithGitLab() {
    await startLogin(cfg, "/", () => {});
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => (url.endsWith("/oauth/token") ? jsonResponse({ access_token: "glo-x" }) : jsonResponse({ user: {} }))),
    );
    await completeLogin(cfg, `?code=c&state=${state}`);
  }

  test("revokes a GitLab sign-in token at GitLab, then forgets it", async () => {
    await signInWithGitLab();
    const fetchMock = vi.fn(async () => new Response("{}"));
    vi.stubGlobal("fetch", fetchMock);
    await forgetForgeToken(cfg);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("https://gitlab.example.com/oauth/revoke");
    expect(Object.fromEntries(new URLSearchParams(String(init.body)))).toEqual({ client_id: "client-1", token: "glo-x" });
    expect(forgeToken(cfg)).toBeNull();
  });

  test("forgets the token even when GitLab doesn't answer", async () => {
    await signInWithGitLab();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => Promise.reject(new TypeError("offline"))),
    );
    await forgetForgeToken(cfg);
    expect(forgeToken(cfg)).toBeNull();
  });

  // A pasted token is the person's own, made and revoked by them.
  test("leaves a pasted personal token alone at the forge", async () => {
    await signInWithGitLab(); // earlier, in the same tab
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse({ user: {} })),
    );
    await loginWithToken(cfg, "glpat-mine");
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    await forgetForgeToken(cfg);
    expect(fetchMock).not.toHaveBeenCalled();
    expect(forgeToken(cfg)).toBeNull();
  });
});

describe("token sign-in", () => {
  const tokenCfg = { ...cfg, token_login: true };

  test("startLogin goes to the sign-in page when token login is on", async () => {
    let target = "";
    await startLogin(tokenCfg, "/datasets/abc", (url) => (target = url));
    expect(target).toBe("/signin");
    expect(sessionStorage.getItem("pullabel.return_to.f1")).toBe("/datasets/abc");
    expect(sessionStorage.getItem("pullabel.pkce_verifier.f1")).toBeNull();
  });

  test("loginWithToken opens a personal-token session and keeps the token for GitLab calls", async () => {
    sessionStorage.setItem("pullabel.return_to.f1", "/datasets/abc");
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      expect(url).toBe("/api/session");
      expect(JSON.parse(String(init?.body))).toEqual({ access_token: "glpat-1", kind: "personal" });
      return jsonResponse({ user: { id: 1, username: "alice", admin: false } });
    });
    vi.stubGlobal("fetch", fetchMock);
    expect(await loginWithToken(cfg, " glpat-1 ")).toBe("/datasets/abc");
    expect(forgeToken(cfg)).toBe("glpat-1");
    expect(sessionStorage.getItem("pullabel.return_to.f1")).toBeNull();
  });

  test("loginWithToken keeps nothing when the server refuses the token", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse({ error: "token_scope" }, 403)),
    );
    await expect(loginWithToken(cfg, "glpat-api")).rejects.toMatchObject({ code: "token_scope" });
    expect(forgeToken(cfg)).toBeNull();
  });
});

describe("oauth on GitHub", () => {
  const gh = testConfig({ forge: "github", forge_url: "https://github.com", client_id: "Iv1.app" });
  const code = {
    device_code: "dev123",
    user_code: "WDJB-MJHT",
    verification_uri: "https://github.com/login/device",
    expires_in: 900,
    interval: 5,
  };

  test("startLogin goes to Pullabel's sign-in page, where GitHub's device code is shown", async () => {
    let target = "";
    await startLogin(gh, "/datasets/abc", (url) => (target = url));
    expect(target).toBe("/signin");
    expect(sessionStorage.getItem("pullabel.return_to.f1")).toBe("/datasets/abc");
  });

  test("device sign-in waits for approval, slows down when asked, then opens a session", async () => {
    sessionStorage.setItem("pullabel.return_to.f1", "/datasets/abc");
    const answers = [
      jsonResponse({ status: "pending", interval: 0 }, 202),
      jsonResponse({ status: "pending", interval: 10 }, 202),
      jsonResponse({ access_token: "ghu_a", refresh_token: "ghr_r", expires_in: 28800 }),
    ];
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "/api/forge/device") return jsonResponse(code);
      if (url === "/api/forge/device/token") {
        expect(JSON.parse(String(init?.body))).toEqual({ device_code: "dev123" });
        return answers.shift()!;
      }
      if (url === "/api/session") {
        expect(JSON.parse(String(init?.body))).toEqual({ access_token: "ghu_a" });
        return jsonResponse({ user: { id: 1, username: "octo", admin: false } });
      }
      throw new Error(`unexpected ${url}`);
    });
    vi.stubGlobal("fetch", fetchMock);
    const waits: number[] = [];
    const started = await startDeviceSignIn();
    expect(started.user_code).toBe("WDJB-MJHT");
    const returnTo = await finishDeviceSignIn(gh, started, { wait: async (ms) => void waits.push(ms) });
    expect(returnTo).toBe("/datasets/abc");
    expect(waits).toEqual([5000, 5000, 10000]);
    expect(forgeToken(gh)).toBe("ghu_a");
    expect(sessionStorage.getItem("pullabel.forge_refresh.f1")).toBe("ghr_r");
  });

  test("device sign-in says so when the code expired or was declined", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse({ error: "expired_token" }, 400)),
    );
    await expect(finishDeviceSignIn(gh, code, { wait: async () => {} })).rejects.toThrow(/code expired/);
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse({ error: "access_denied" }, 400)),
    );
    await expect(finishDeviceSignIn(gh, code, { wait: async () => {} })).rejects.toThrow(/declined/);
  });

  test("device sign-in stops when cancelled", async () => {
    const ctrl = new AbortController();
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => jsonResponse({ status: "pending", interval: 0 }, 202)),
    );
    const p = finishDeviceSignIn(gh, code, {
      wait: async () => ctrl.abort(),
      signal: ctrl.signal,
    });
    await expect(p).rejects.toThrow(/cancelled/);
  });

  test("refreshForgeToken swaps in a new token, once for calls at the same time", async () => {
    sessionStorage.setItem("pullabel.forge_token.f1", "ghu_old");
    sessionStorage.setItem("pullabel.forge_refresh.f1", "ghr_r");
    const fetchMock = vi.fn(async () => jsonResponse({ access_token: "ghu_new", refresh_token: "ghr_s", expires_in: 28800 }));
    vi.stubGlobal("fetch", fetchMock);
    const [a, b] = await Promise.all([refreshForgeToken(gh), refreshForgeToken(gh)]);
    expect([a, b]).toEqual([true, true]);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(forgeToken(gh)).toBe("ghu_new");
    expect(sessionStorage.getItem("pullabel.forge_refresh.f1")).toBe("ghr_s");
  });

  test("refreshForgeToken without a refresh token says no", async () => {
    expect(await refreshForgeToken(gh)).toBe(false);
  });
});

describe("oauth on Gitea", () => {
  const gt = testConfig({ forge: "gitea", forge_url: "https://gitea.example.com", client_id: "app-1" });

  test("startLogin goes to Gitea's authorize page, asking only to read", async () => {
    let target = "";
    await startLogin(gt, "/datasets/abc", (url) => (target = url));
    const u = new URL(target);
    expect(u.origin + u.pathname).toBe("https://gitea.example.com/login/oauth/authorize");
    expect(u.searchParams.get("scope")).toBe("read:repository read:organization read:user");
    expect(u.searchParams.get("code_challenge_method")).toBe("S256");
  });

  test("completeLogin exchanges the code at Gitea and keeps the refresh token", async () => {
    await startLogin(gt, "/", () => {});
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    const fetchMock = vi.fn(async (url: string) => {
      if (url === "https://gitea.example.com/login/oauth/access_token")
        return jsonResponse({ access_token: "eyJ.a.b", refresh_token: "r1" });
      if (url === "/api/session") return jsonResponse({ user: { id: 1, username: "alice", admin: false } });
      throw new Error(`unexpected ${url}`);
    });
    vi.stubGlobal("fetch", fetchMock);
    await completeLogin(gt, `?code=c&state=${state}`);
    expect(forgeToken(gt)).toBe("eyJ.a.b");
    expect(sessionStorage.getItem("pullabel.forge_refresh.f1")).toBe("r1");
    // Signing out forgets both, and everything else signing in left behind.
    await forgetForgeToken(gt);
    expect(Object.keys(sessionStorage)).toEqual([]);
  });

  test("completeLogin names Gitea when sign-in failed", async () => {
    await startLogin(gt, "/", () => {});
    const state = sessionStorage.getItem("pullabel.oauth_state.f1");
    await expect(completeLogin(gt, `?error=access_denied&state=${state}`)).rejects.toThrow(/^Gitea sign-in failed/);
  });

  test("refreshForgeToken renews the token at Gitea itself, without a client secret", async () => {
    sessionStorage.setItem("pullabel.forge_token.f1", "old");
    sessionStorage.setItem("pullabel.forge_refresh.f1", "r1");
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      expect(url).toBe("https://gitea.example.com/login/oauth/access_token");
      expect(Object.fromEntries(new URLSearchParams(String(init?.body)))).toEqual({
        grant_type: "refresh_token",
        refresh_token: "r1",
        client_id: "app-1",
      });
      return jsonResponse({ access_token: "new", refresh_token: "r2" });
    });
    vi.stubGlobal("fetch", fetchMock);
    expect(await refreshForgeToken(gt)).toBe(true);
    expect(forgeToken(gt)).toBe("new");
    expect(sessionStorage.getItem("pullabel.forge_refresh.f1")).toBe("r2");
  });

  // Only Gitea (at the forge) and GitHub (through the server) refresh.
  test("refreshForgeToken doesn't try on Forgejo or GitLab", async () => {
    sessionStorage.setItem("pullabel.forge_refresh.f1", "r1");
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    expect(await refreshForgeToken({ ...gt, forge: "forgejo" })).toBe(false);
    expect(await refreshForgeToken(cfg)).toBe(false);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  test("Forgejo signs in on Pullabel's page, with a token", async () => {
    let target = "";
    await startLogin({ ...gt, forge: "forgejo", client_id: "", token_login: true }, "/x", (url) => (target = url));
    expect(target).toBe("/signin");
  });
});
