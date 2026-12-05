import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link, Route, Routes, useLocation } from "react-router-dom";
import { api, Unauthenticated, type User } from "./api";
import { getConfig } from "./config";
import { setUnauthorizedHandler } from "./gitlab";
import { clearGitlabToken, startLogin } from "./oauth";
import AddMRs from "./pages/AddMRs";
import Callback from "./pages/Callback";
import DatasetEdit from "./pages/DatasetEdit";
import Datasets from "./pages/Datasets";
import Label from "./pages/Label";
import { SessionContext, type SessionValue } from "./session";

export default function App() {
  return (
    <Routes>
      <Route path="/callback" element={<Callback />} />
      <Route path="*" element={<SignedIn>{<Pages />}</SignedIn>} />
    </Routes>
  );
}

function Pages() {
  return (
    <Routes>
      <Route path="/" element={<Datasets />} />
      <Route path="/datasets/new" element={<DatasetEdit />} />
      <Route path="/datasets/:id/edit" element={<DatasetEdit />} />
      <Route path="/datasets/:id/add" element={<AddMRs />} />
      <Route path="/datasets/:id/label" element={<Label />} />
    </Routes>
  );
}

// SignedIn loads the current user, or sends the browser through GitLab sign-in
// and back to the page it was on.
export function SignedIn({ children }: { children: ReactNode }) {
  const location = useLocation();
  const here = useRef(location);
  here.current = location;
  const [session, setSession] = useState<SessionValue | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      const cfg = await getConfig();
      // An expired or missing GitLab token sends the user through sign-in and back here.
      setUnauthorizedHandler(() => {
        clearGitlabToken();
        startLogin(cfg, here.current.pathname + here.current.search);
      });
      try {
        const { user } = await api.get<{ user: User }>("/api/me");
        if (!cancelled) setSession({ user, cfg });
      } catch (e) {
        if (e instanceof Unauthenticated) await startLogin(cfg, location.pathname + location.search);
        else if (!cancelled) setError(String(e));
      }
    })().catch((e) => setError(String(e)));
    return () => {
      cancelled = true;
    };
    // Only on first mount: navigation inside the app keeps the session.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (error) return <p className="error">Couldn't load Pullabel: {error}</p>;
  if (!session) return <p className="muted">Signing in…</p>;
  return (
    <SessionContext.Provider value={session}>
      <header className="top">
        <Link to="/" className="brand">
          Pullabel Annotate
        </Link>
        <span className="muted">{session.user.username}</span>
      </header>
      <main>{children}</main>
    </SessionContext.Provider>
  );
}
