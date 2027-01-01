import { useEffect, useRef, useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { getConfig, type Config } from "../config";
import { finishDeviceSignIn, loginWithToken, returnToAfterSignIn, startDeviceSignIn, startOAuth, type DeviceCode } from "../oauth";
import { explainSignInError } from "../signinErrors";
import { terms } from "../terms";

// SignIn offers the forge's app sign-in when one is configured, and pasting a
// personal access token when the server allows it. On GitHub the app sign-in
// is a device code: the page shows it, the user approves it on GitHub, and
// the page notices by itself.
export default function SignIn() {
  const navigate = useNavigate();
  const [cfg, setCfg] = useState<Config | null>(null);
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [device, setDevice] = useState<DeviceCode | null>(null);
  const [copied, setCopied] = useState(false);
  const stop = useRef<AbortController | null>(null);

  useEffect(() => {
    getConfig().then(setCfg, (e) => setError(String(e)));
    return () => stop.current?.abort();
  }, []);

  async function signInWithDevice() {
    setError(null);
    stop.current?.abort();
    const ctrl = new AbortController();
    stop.current = ctrl;
    try {
      const code = await startDeviceSignIn();
      setDevice(code);
      navigate(await finishDeviceSignIn(cfg!, code, { signal: ctrl.signal }), { replace: true });
    } catch (err) {
      if (ctrl.signal.aborted) return;
      setDevice(null);
      setError(explainSignInError(err, cfg?.forge));
    }
  }

  function cancelDevice() {
    stop.current?.abort();
    setDevice(null);
  }

  async function copyCode(code: string) {
    await navigator.clipboard?.writeText(code).catch(() => {});
    setCopied(true);
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      navigate(await loginWithToken(cfg!, token), { replace: true });
    } catch (err) {
      setError(explainSignInError(err, cfg?.forge));
      setToken("");
      setBusy(false);
    }
  }

  if (!cfg) return error ? <p className="error">{error}</p> : <p className="muted">Loading…</p>;

  const t = terms(cfg.forge);
  const github = cfg.forge === "github";
  const gitea = cfg.forge === "gitea" || cfg.forge === "forgejo";
  const createURL = github
    ? `${cfg.forge_url}/settings/personal-access-tokens/new`
    : gitea
      ? `${cfg.forge_url}/user/settings/applications`
      : `${cfg.forge_url}/-/user_settings/personal_access_tokens?${new URLSearchParams({ name: "Pullabel", scopes: "read_api" })}`;

  return (
    <main className="signin">
      <h1>Sign in to Pullabel Annotate</h1>
      {device ? (
        <section className="device" aria-label="Approve on GitHub">
          <p>Enter this code on GitHub to sign in:</p>
          <p className="device-code">
            <code>{device.user_code}</code>
            <button type="button" onClick={() => copyCode(device.user_code)}>
              {copied ? "Copied" : "Copy"}
            </button>
          </p>
          <a className="button primary wide" href={device.verification_uri} target="_blank" rel="noopener noreferrer">
            Open GitHub to approve
          </a>
          <p className="muted small" role="status">
            Waiting for you to approve it on GitHub. This page signs you in by itself.
          </p>
          <button type="button" className="link" onClick={cancelDevice}>
            Cancel
          </button>
        </section>
      ) : null}
      {cfg.client_id && !device && (
        <>
          <button
            type="button"
            className="primary wide"
            onClick={() => (github ? signInWithDevice() : startOAuth(cfg, returnToAfterSignIn(cfg)))}
          >
            Sign in with {t.name}
          </button>
          {cfg.token_login && <p className="or muted">or paste a personal access token</p>}
        </>
      )}
      {cfg.token_login && !device && (
        <form onSubmit={submit}>
          <label htmlFor="pat">Personal access token</label>
          <input
            id="pat"
            className="token"
            type="password"
            autoComplete="off"
            spellCheck={false}
            placeholder={github ? "github_pat_…" : gitea ? "" : "glpat-…"}
            value={token}
            onChange={(e) => setToken(e.target.value)}
            required
          />
          <p className="muted small">
            {github ? (
              <>
                Use a fine-grained token for the repositories to label, with only <strong>Pull requests</strong> and{" "}
                <strong>Contents</strong> set to read.{" "}
              </>
            ) : gitea ? (
              <>Give the token read access to repository, organization and user, and no other permissions. </>
            ) : (
              <>
                Use a token with only the <code>read_api</code> scope.{" "}
              </>
            )}
            <a href={createURL} target="_blank" rel="noreferrer">
              Create a token on {t.name}
            </a>
            . It stays in this browser tab; the Pullabel server uses it once to look up who you are and doesn't keep it.
          </p>
          {error && <p className="error">{error}</p>}
          <button type="submit" className="primary wide" disabled={busy || !token.trim()}>
            Sign in with token
          </button>
        </form>
      )}
      {!cfg.token_login && error && <p className="error">{error}</p>}
    </main>
  );
}
