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
import { base } from "./base";
import type { Config } from "./config";
import { terms } from "./terms";

// What signing in leaves in the tab. Each is kept under the forge's ID, so that
// nothing of one forge's is ever sent to another: not when both are open in the
// same tab, nor when one is removed and the other gets its address.
const VERIFIER = "pullabel.pkce_verifier";
const STATE = "pullabel.oauth_state";
const RETURN_TO = "pullabel.return_to";
const TOKEN = "pullabel.forge_token";
const REFRESH = "pullabel.forge_refresh";
// Set when the token came from the forge's sign-in, not pasted by the person.
const SIGNED_IN = "pullabel.forge_signed_in";

const load = (cfg: Config, name: string) => sessionStorage.getItem(`${name}.${cfg.id}`);
const save = (cfg: Config, name: string, value: string) => sessionStorage.setItem(`${name}.${cfg.id}`, value);
const forget = (cfg: Config, ...names: string[]) => names.forEach((name) => sessionStorage.removeItem(`${name}.${cfg.id}`));

// Every forge sends people back to the same page, at the root, so one sign-in
// app can serve several connections. SIGNIN_BASE tells that page which forge
// the sign-in started from.
const redirectURI = () => `${location.origin}/callback`;
const SIGNIN_BASE = "pullabel.signin_base";

// callbackAddress is where the page at the root goes on to: the same one under
// the forge that sign-in started from, or the start if that isn't known.
export function callbackAddress(search: string): string {
  const from = sessionStorage.getItem(SIGNIN_BASE) ?? "";
  return /^\/[a-z0-9][a-z0-9-]{0,38}[a-z0-9]$/.test(from) ? `${from}/callback${search}` : "/";
}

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
    save(cfg, RETURN_TO, returnTo);
    redirect(`${base()}/signin`);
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
  save(cfg, VERIFIER, verifier);
  save(cfg, STATE, state);
  save(cfg, RETURN_TO, returnTo);
  sessionStorage.setItem(SIGNIN_BASE, base());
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
  const verifier = load(cfg, VERIFIER);
  const state = load(cfg, STATE);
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
  await keep(cfg, (await res.json()) as Tokens, cfg.forge === "gitea");

  forget(cfg, VERIFIER, STATE);
  sessionStorage.removeItem(SIGNIN_BASE);
  return takeReturnTo(cfg);
}

// keep opens a session with a forge token, and keeps the token (and, where
// it's used, the refresh token) only once the server has accepted it.
async function keep(cfg: Config, tokens: Tokens, refreshable: boolean): Promise<void> {
  await api.send("POST", "/api/session", { access_token: tokens.access_token });
  save(cfg, TOKEN, tokens.access_token);
  save(cfg, SIGNED_IN, "1");
  if (refreshable && tokens.refresh_token) save(cfg, REFRESH, tokens.refresh_token);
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
  cfg: Config,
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
    await keep(cfg, answer, true);
    return takeReturnTo(cfg);
  }
}

// loginWithToken opens a session with a pasted personal access token and
// returns where to go next. The token is kept only if the server accepts it.
export async function loginWithToken(cfg: Config, raw: string): Promise<string> {
  const token = raw.trim();
  await api.send("POST", "/api/session", { access_token: token, kind: "personal" });
  forget(cfg, SIGNED_IN);
  save(cfg, TOKEN, token);
  return takeReturnTo(cfg);
}

// returnToAfterSignIn is where sign-in will go back to, without clearing it.
export function returnToAfterSignIn(cfg: Config): string {
  return load(cfg, RETURN_TO) || "/";
}

function takeReturnTo(cfg: Config): string {
  const to = returnToAfterSignIn(cfg);
  forget(cfg, RETURN_TO);
  return to;
}

export function forgeToken(cfg: Config): string | null {
  return load(cfg, TOKEN);
}

export function clearForgeToken(cfg: Config): void {
  forget(cfg, TOKEN, REFRESH, SIGNED_IN);
}

// forgetForgeToken is sign-out's end of the token: on GitLab, a token from
// sign-in is revoked at GitLab first, so a copy taken earlier stops working
// too. That's best effort and quick; the token is forgotten either way.
// GitHub needs the app's client secret to revoke, which Pullabel doesn't
// have, Gitea has no revoke endpoint, and a pasted token is the person's own.
export async function forgetForgeToken(cfg: Config): Promise<void> {
  const token = forgeToken(cfg);
  if (cfg.forge === "gitlab" && token && load(cfg, SIGNED_IN)) {
    await fetch(`${cfg.forge_url}/oauth/revoke`, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams({ client_id: cfg.client_id, token }).toString(),
      signal: AbortSignal.timeout(3000),
    }).catch(() => {});
  }
  clearForgeToken(cfg);
}

let refreshing: Promise<boolean> | null = null;

// refreshForgeToken renews an expired token with its refresh token: at Gitea
// itself, which refreshes PKCE tokens without a client secret, or a GitHub
// App token relayed by the server. Other forges don't refresh. Calls made at
// the same time share one refresh. It says whether there's a new token.
export function refreshForgeToken(cfg: Config): Promise<boolean> {
  if (cfg.forge !== "gitea" && cfg.forge !== "github") return Promise.resolve(false);
  refreshing ??= (async () => {
    const refresh = load(cfg, REFRESH);
    if (!refresh) return false;
    try {
      const t =
        cfg.forge === "gitea"
          ? await refreshAtForge(cfg, refresh)
          : await api.send<Tokens>("POST", "/api/forge/refresh", { refresh_token: refresh });
      save(cfg, TOKEN, t.access_token);
      if (t.refresh_token) save(cfg, REFRESH, t.refresh_token);
      return true;
    } catch {
      forget(cfg, REFRESH);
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
