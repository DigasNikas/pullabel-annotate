// GitLab sign-in, done entirely in the browser: OAuth 2.0 + PKCE, or (when the
// server allows it) a pasted read_api personal access token. Either way the
// token lives in sessionStorage only and is handed to the Pullabel server
// once, so it can look up who you are.
import { api } from "./api";
import type { Config } from "./config";

const VERIFIER = "pullabel.pkce_verifier";
const STATE = "pullabel.oauth_state";
const RETURN_TO = "pullabel.return_to";
const TOKEN = "pullabel.gitlab_token";

const redirectURI = () => `${location.origin}/callback`;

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
  if (cfg.token_login) {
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
    scope: "read_api",
    code_challenge: await challengeFor(verifier),
    code_challenge_method: "S256",
  });
  redirect(`${cfg.forge_url}/oauth/authorize?${params}`);
}

// completeLogin finishes the redirect from GitLab and returns where to go next.
export async function completeLogin(cfg: Config, search: string): Promise<string> {
  const q = new URLSearchParams(search);
  if (q.get("error")) throw new Error(`GitLab sign-in failed: ${q.get("error_description") ?? q.get("error")}`);
  const verifier = sessionStorage.getItem(VERIFIER);
  const state = sessionStorage.getItem(STATE);
  if (!verifier || !state || q.get("state") !== state) throw new Error("Sign-in state mismatch. Please try again.");

  const res = await fetch(`${cfg.forge_url}/oauth/token`, {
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
  if (!res.ok) throw new Error(`GitLab token exchange failed (${res.status})`);
  const { access_token } = (await res.json()) as { access_token: string };
  // Keep the token only once the server has accepted it, as loginWithToken does.
  await api.send("POST", "/api/session", { access_token });
  sessionStorage.setItem(TOKEN, access_token);

  const returnTo = sessionStorage.getItem(RETURN_TO) || "/";
  for (const k of [VERIFIER, STATE, RETURN_TO]) sessionStorage.removeItem(k);
  return returnTo;
}

// loginWithToken opens a session with a pasted personal access token and
// returns where to go next. The token is kept only if the server accepts it.
export async function loginWithToken(raw: string): Promise<string> {
  const token = raw.trim();
  await api.send("POST", "/api/session", { access_token: token, kind: "personal" });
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

export function gitlabToken(): string | null {
  return sessionStorage.getItem(TOKEN);
}

export function clearGitlabToken(): void {
  sessionStorage.removeItem(TOKEN);
}
