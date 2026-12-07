import { useEffect, useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { getConfig, type Config } from "../config";
import { loginWithToken, returnToAfterSignIn, startOAuth } from "../oauth";
import { explainSignInError } from "../signinErrors";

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
      setError(explainSignInError(err));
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
    <main className="signin">
      <h1>Sign in to Pullabel Annotate</h1>
      {cfg.client_id && (
        <>
          <button type="button" className="primary wide" onClick={() => startOAuth(cfg, returnToAfterSignIn())}>
            Sign in with GitLab
          </button>
          <p className="or muted">or paste a personal access token</p>
        </>
      )}
      <form onSubmit={submit}>
        <label htmlFor="pat">Personal access token</label>
        <input
          id="pat"
          className="token"
          type="password"
          autoComplete="off"
          spellCheck={false}
          placeholder="glpat-…"
          value={token}
          onChange={(e) => setToken(e.target.value)}
          required
        />
        <p className="muted small">
          Use a token with only the <code>read_api</code> scope.{" "}
          <a href={createURL} target="_blank" rel="noreferrer">
            Create a token on GitLab
          </a>
          . It stays in this browser tab; the Pullabel server uses it once to look up who you are and doesn't keep it.
        </p>
        {error && <p className="error">{error}</p>}
        <button type="submit" className="primary wide" disabled={busy || !token.trim()}>
          Sign in with token
        </button>
      </form>
    </main>
  );
}
