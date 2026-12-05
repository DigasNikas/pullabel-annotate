import { useEffect, useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { ApiError, Unauthenticated } from "../api";
import { getConfig, type Config } from "../config";
import { loginWithToken, returnToAfterSignIn, startOAuth } from "../oauth";

// SignIn is shown when the server allows personal access token sign-in. It
// also offers OAuth when an OAuth app is configured.
export default function SignIn() {
  const navigate = useNavigate();
  const [cfg, setCfg] = useState<Config | null>(null);
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    getConfig().then(setCfg, (e) => setError(String(e)));
  }, []);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      navigate(await loginWithToken(token), { replace: true });
    } catch (err) {
      setError(explain(err));
      setToken("");
      setBusy(false);
    }
  }

  if (!cfg) return error ? <p className="error">{error}</p> : <p className="muted">Loading…</p>;

  const createURL = `${cfg.forge_url}/-/user_settings/personal_access_tokens?${new URLSearchParams({
    name: "Pullabel",
    scopes: "read_api",
  })}`;

  return (
    <main>
      <h1>Sign in to Pullabel Annotate</h1>
      {cfg.client_id && (
        <p>
          <button type="button" className="primary" onClick={() => startOAuth(cfg, returnToAfterSignIn())}>
            Sign in with GitLab
          </button>
        </p>
      )}
      <form onSubmit={submit}>
        <label>
          Personal access token
          <input
            type="password"
            autoComplete="off"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            required
          />
        </label>
        <p className="muted">
          Use a token with only the <code>read_api</code> scope.{" "}
          <a href={createURL} target="_blank" rel="noreferrer">
            Create a token on GitLab
          </a>
          . It stays in this browser tab; the Pullabel server uses it once to look up who you are and doesn't keep it.
        </p>
        {error && <p className="error">{error}</p>}
        <button type="submit" disabled={busy || !token.trim()}>
          Sign in
        </button>
      </form>
    </main>
  );
}

function explain(err: unknown): string {
  if (err instanceof Unauthenticated) return "GitLab didn't accept that token. Check it hasn't expired or been revoked.";
  if (err instanceof ApiError && err.status === 403) {
    switch (err.code) {
      case "token_scope":
        return "That token can do more than read. Create one with only the read_api scope.";
      case "token_login_disabled":
        return "Token sign-in is turned off on this server.";
      case "not_allowed":
        return "Your GitLab account isn't in a group allowed to use this Pullabel.";
    }
  }
  if (err instanceof ApiError && err.code === "forge_unavailable") return "Couldn't reach GitLab. Try again in a moment.";
  return String(err);
}
