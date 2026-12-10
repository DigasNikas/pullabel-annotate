// Forge sign-in, or (when the server allows it) a pasted read-only personal
// access token. GitLab and Gitea: OAuth 2.0 + PKCE, entirely in the browser.
// Forgejo: personal access tokens only, since its OAuth tokens can't be
// limited to reading. GitHub:
// the device flow, where GitHub shows a short code to approve and needs no
// client secret; its endpoints can't be called from a page, so the Pullabel
// server relays them and keeps nothing. Either way the token lives in
// sessionStorage only and is handed to the Pullabel server once, so it can
// look up who you are.
import { api, ApiError } from "./api";
import type { Config } from "./config";
import { terms } from "./terms";

const VERIFIER = "pullabel.pkce_verifier";
const STATE = "pullabel.oauth_state";
const RETURN_TO = "pullabel.return_to";
const TOKEN = "pullabel.forge_token";
const REFRESH = "pullabel.forge_refresh";
// Set when the token came from the forge's sign-in, not pasted by the person.
const SIGNED_IN = "pullabel.forge_signed_in";

const redirectURI = () => `${location.origin}/callback`;

// Where each forge's OAuth endpoints are, and the scopes that only read.
const oauthOf = (cfg: Config) =>
  cfg.forge === "gitea"
    ? {
        authorize: `${cfg.forge_url}/login/oauth/authorize`,
        token: `${cfg.forge_url}/login/oauth/access_token`,
        scope: "read:repository read:organization read:user",
      }
    : { authorize: `${cfg.forge_url}/oauth/authorize`, token: `${cfg.forge_url}/oauth/token`, scope: "read_api" };

function base64url(bytes: Uint8Array): string {
  let s = "";
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function randomString(length: number): string {
  const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~";
  const bytes = crypto.getRandomValues(new Uint8Array(length));
  return Array.from(bytes, (b) => chars[b % chars.length]).join("");
}

export async function challengeFor(verifier: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier));
  return base64url(new Uint8Array(digest));
}

// startLogin sends the browser to sign in and remembers where to come back to.
// With token login on, that's Pullabel's own sign-in page, which also offers
// OAuth when an app is configured.
export async function startLogin(
  cfg: Config,
  returnTo: string,
  redirect: (url: string) => void = (url) => location.assign(url),
): Promise<void> {
  if (cfg.token_login || cfg.forge === "github" || cfg.forge === "forgejo") {
    sessionStorage.setItem(RETURN_TO, returnTo);
    redirect("/signin");
    return;
  }
  await startOAuth(cfg, returnTo, redirect);
}

export async function startOAuth(
  cfg: Config,
  returnTo: string,
  redirect: (url: string) => void = (url) => location.assign(url),
): Promise<void> {
  const verifier = randomString(64);
  const state = randomString(32);
  sessionStorage.setItem(VERIFIER, verifier);
  sessionStorage.setItem(STATE, state);
  sessionStorage.setItem(RETURN_TO, returnTo);
  const params = new URLSearchParams({
    client_id: cfg.client_id,
    redirect_uri: redirectURI(),
    response_type: "code",
    state,
    code_challenge: await challengeFor(verifier),
    code_challenge_method: "S256",
  });
  const o = oauthOf(cfg);
  params.set("scope", o.scope);
  redirect(`${o.authorize}?${params}`);
}

type Tokens = { access_token: string; refresh_token?: string };

// completeLogin finishes the redirect from the forge and returns where to go next.
export async function completeLogin(cfg: Config, search: string): Promise<string> {
  const q = new URLSearchParams(search);
  const name = terms(cfg.forge).name;
  // State first: anyone can link here with an error, and its text would show
  // on Pullabel's page. The forge's own wording isn't shown either.
  const verifier = sessionStorage.getItem(VERIFIER);
  const state = sessionStorage.getItem(STATE);
  if (!verifier || !state || q.get("state") !== state) throw new Error("Sign-in state mismatch. Please try again.");
  if (q.get("error"))
    throw new Error(
      q.get("error") === "access_denied"
        ? `${name} sign-in failed: access was declined.`
        : `${name} sign-in failed. Try again, and if it keeps failing, ask whoever runs Pullabel to check the app's settings.`,
    );

  const res = await fetch(oauthOf(cfg).token, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({
      client_id: cfg.client_id,
      code: q.get("code") ?? "",
      grant_type: "authorization_code",
      redirect_uri: redirectURI(),
      code_verifier: verifier,
    }).toString(),
  });
  if (!res.ok) throw new Error(`${name} token exchange failed (${res.status})`);
  // Only Gitea tokens are refreshed (GitLab sends people back to sign in),
  // so elsewhere a refresh token would be a credential with nothing to do.
  await keep((await res.json()) as Tokens, cfg.forge === "gitea");

  const returnTo = sessionStorage.getItem(RETURN_TO) || "/";
  for (const k of [VERIFIER, STATE, RETURN_TO]) sessionStorage.removeItem(k);
  return returnTo;
}

// keep opens a session with a forge token, and keeps the token (and, where
// it's used, the refresh token) only once the server has accepted it.
async function keep(tokens: Tokens, refreshable: boolean): Promise<void> {
  await api.send("POST", "/api/session", { access_token: tokens.access_token });
  sessionStorage.setItem(TOKEN, tokens.access_token);
  sessionStorage.setItem(SIGNED_IN, "1");
  if (refreshable && tokens.refresh_token) sessionStorage.setItem(REFRESH, tokens.refresh_token);
}

export type DeviceCode = { device_code: string; user_code: string; verification_uri: string; expires_in: number; interval: number };

// startDeviceSignIn asks GitHub, through the server, for a code the user
// approves at verification_uri.
export function startDeviceSignIn(): Promise<DeviceCode> {
  return api.send<DeviceCode>("POST", "/api/forge/device", {});
}

const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

// finishDeviceSignIn checks every few seconds whether the user approved the
// code, as GitHub asks, then opens a session and returns where to go next.
export async function finishDeviceSignIn(
  code: DeviceCode,
  opts: { wait?: (ms: number) => Promise<void>; signal?: AbortSignal } = {},
): Promise<string> {
  const wait = opts.wait ?? sleep;
  let interval = Math.max(code.interval, 1);
  const deadline = Date.now() + code.expires_in * 1000;
  for (;;) {
    await wait(interval * 1000);
    if (opts.signal?.aborted) throw new Error("Sign-in cancelled.");
    if (Date.now() > deadline) throw new Error("The code expired before it was approved. Start again for a new one.");
    let answer: Tokens & { status?: string; interval?: number };
    try {
      answer = await api.send("POST", "/api/forge/device/token", { device_code: code.device_code });
    } catch (e) {
      if (e instanceof ApiError && e.code === "expired_token")
        throw new Error("The code expired before it was approved. Start again for a new one.", { cause: e });
      if (e instanceof ApiError && e.code === "access_denied") throw new Error("The sign-in was declined on GitHub.", { cause: e });
      throw e;
    }
    if (answer.status === "pending") {
      if (answer.interval) interval = answer.interval;
      continue;
    }
    await keep(answer, true);
    return takeReturnTo();
  }
}

// loginWithToken opens a session with a pasted personal access token and
// returns where to go next. The token is kept only if the server accepts it.
export async function loginWithToken(raw: string): Promise<string> {
  const token = raw.trim();
  await api.send("POST", "/api/session", { access_token: token, kind: "personal" });
  sessionStorage.removeItem(SIGNED_IN);
  sessionStorage.setItem(TOKEN, token);
  return takeReturnTo();
}

// returnToAfterSignIn is where sign-in will go back to, without clearing it.
export function returnToAfterSignIn(): string {
  return sessionStorage.getItem(RETURN_TO) || "/";
}

function takeReturnTo(): string {
  const to = returnToAfterSignIn();
  sessionStorage.removeItem(RETURN_TO);
  return to;
}

export function forgeToken(): string | null {
  return sessionStorage.getItem(TOKEN);
}

export function clearForgeToken(): void {
  sessionStorage.removeItem(TOKEN);
  sessionStorage.removeItem(REFRESH);
  sessionStorage.removeItem(SIGNED_IN);
}

// forgetForgeToken is sign-out's end of the token: on GitLab, a token from
// sign-in is revoked at GitLab first, so a copy taken earlier stops working
// too. That's best effort and quick; the token is forgotten either way.
// GitHub needs the app's client secret to revoke, which Pullabel doesn't
// have, Gitea has no revoke endpoint, and a pasted token is the person's own.
export async function forgetForgeToken(cfg: Config | null): Promise<void> {
  const token = sessionStorage.getItem(TOKEN);
  if (cfg?.forge === "gitlab" && token && sessionStorage.getItem(SIGNED_IN)) {
    await fetch(`${cfg.forge_url}/oauth/revoke`, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams({ client_id: cfg.client_id, token }).toString(),
      signal: AbortSignal.timeout(3000),
    }).catch(() => {});
  }
  clearForgeToken();
}

let refreshing: Promise<boolean> | null = null;

// refreshForgeToken renews an expired token with its refresh token: at Gitea
// itself, which refreshes PKCE tokens without a client secret, or a GitHub
// App token relayed by the server. Other forges don't refresh. Calls made at
// the same time share one refresh. It says whether there's a new token.
export function refreshForgeToken(cfg: Config): Promise<boolean> {
  if (cfg.forge !== "gitea" && cfg.forge !== "github") return Promise.resolve(false);
  refreshing ??= (async () => {
    const refresh = sessionStorage.getItem(REFRESH);
    if (!refresh) return false;
    try {
      const t =
        cfg.forge === "gitea"
          ? await refreshAtForge(cfg, refresh)
          : await api.send<Tokens>("POST", "/api/forge/refresh", { refresh_token: refresh });
      sessionStorage.setItem(TOKEN, t.access_token);
      if (t.refresh_token) sessionStorage.setItem(REFRESH, t.refresh_token);
      return true;
    } catch {
      sessionStorage.removeItem(REFRESH);
      return false;
    }
  })().finally(() => (refreshing = null));
  return refreshing;
}

async function refreshAtForge(cfg: Config, refresh: string): Promise<Tokens> {
  const res = await fetch(oauthOf(cfg).token, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ grant_type: "refresh_token", refresh_token: refresh, client_id: cfg.client_id }).toString(),
  });
  if (!res.ok) throw new Error(`refresh failed (${res.status})`);
  return (await res.json()) as Tokens;
}
