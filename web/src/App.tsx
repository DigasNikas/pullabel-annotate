import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link, Navigate, Route, Routes, useLocation, useNavigate, useParams } from "react-router-dom";
import { api, setUnauthenticatedHandler, Unauthenticated, type User } from "./api";
import { getConfig, type Config } from "./config";
import { setUnauthorizedHandler } from "./forge";
import { clearForgeToken, forgeToken, forgetForgeToken, startLogin } from "./oauth";
import Access from "./pages/Access";
import Callback from "./pages/Callback";
import DatasetEdit from "./pages/DatasetEdit";
import Datasets from "./pages/Datasets";
import Home from "./pages/Home";
import Label from "./pages/Label";
import Mine from "./pages/Mine";
import Progress from "./pages/Progress";
import SignIn from "./pages/SignIn";
import { SessionContext, type SessionValue } from "./session";

export default function App() {
  return (
    <Routes>
      <Route path="/callback" element={<Callback />} />
      <Route path="/signin" element={<SignIn />} />
      <Route path="*" element={<SignedIn>{<Pages />}</SignedIn>} />
    </Routes>
  );
}

function Pages() {
  return (
    <Routes>
      <Route path="/" element={<Datasets />} />
      <Route path="/access" element={<Access />} />
      <Route path="/datasets/new" element={<DatasetEdit />} />
      <Route path="/datasets/:id/edit" element={<DatasetEdit />} />
      <Route path="/datasets/:id/add" element={<OldAddMRs />} />
      <Route path="/datasets/:id/label" element={<Label />} />
      <Route path="/datasets/:id/mine" element={<Mine />} />
      <Route path="/datasets/:id/progress" element={<Progress />} />
    </Routes>
  );
}

// SignedIn loads the current user, or sends the browser through GitLab sign-in
// and back to the page it was on.
export function SignedIn({ children }: { children: ReactNode }) {
  const location = useLocation();
  const navigate = useNavigate();
  const here = useRef(location);
  here.current = location;
  const [session, setSession] = useState<SessionValue | null>(null);
  const [error, setError] = useState<string | null>(null);
  // Signed-out visitors at "/" get the home page instead of a redirect. It
  // offers sign-in only when a Pullabel server is behind it.
  const [home, setHome] = useState<{ signIn?: () => void } | null>(null);
  const redirecting = useRef(false);
  const cfgRef = useRef<Config | null>(null);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      let cfg: Config;
      try {
        cfg = await getConfig();
      } catch (e) {
        // No Pullabel server answering: the home page is a plain website.
        if (here.current.pathname === "/") {
          if (!cancelled) setHome({});
          return;
        }
        throw e;
      }
      cfgRef.current = cfg;
      // Several requests can fail at once (a page and its prefetch); start sign-in
      // only once, or the second start overwrites the first one's PKCE state.
      const signIn = () => {
        if (redirecting.current) return;
        redirecting.current = true;
        startLogin(cfg, here.current.pathname + here.current.search);
      };
      // An expired or missing GitLab token, or an expired Pullabel session,
      // sends the user through sign-in and back to this page.
      setUnauthorizedHandler(() => {
        clearForgeToken();
        signIn();
      });
      // Not yet: a 401 from the first /api/me decides between the home page
      // and sign-in below.
      setUnauthenticatedHandler(() => {});
      try {
        const { user } = await api.get<{ user: User }>("/api/me");
        setUnauthenticatedHandler(signIn);
        // The session cookie is shared across tabs but the GitLab token is kept
        // per tab: a new tab needs to sign in before it can read GitLab. On
        // GitLab.com that shows GitLab's "Authorize" screen each time, because
        // GitLab only skips it for confidential or instance-trusted apps.
        if (!forgeToken()) {
          signIn();
          return;
        }
        if (!cancelled) setSession({ user, cfg });
      } catch (e) {
        if (cancelled) return;
        if (!(e instanceof Unauthenticated)) setError(String(e));
        else if (here.current.pathname === "/") setHome({ signIn: () => startLogin(cfg, "/") });
        else signIn();
      }
    })().catch((e) => setError(String(e)));
    return () => {
      cancelled = true;
    };
    // Only on first mount: navigation inside the app keeps the session.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function signOut() {
    // Requests still in flight will fail with 401; don't let them start sign-in.
    redirecting.current = true;
    const cfg = cfgRef.current;
    await Promise.all([api.send("DELETE", "/api/session").catch(() => {}), forgetForgeToken(cfg)]);
    // Land on the home page, which doesn't start sign-in by itself.
    setSession(null);
    if (cfg) setHome({ signIn: () => startLogin(cfg, "/") });
    navigate("/", { replace: true });
  }

  if (error) return <p className="error">Couldn't load Pullabel: {error}</p>;
  if (home) return <Home onSignIn={home.signIn} />;
  if (!session) return <p className="muted">Signing in…</p>;
  return (
    <SessionContext.Provider value={session}>
      <header className="top">
        <Link to="/" className="brand">
          Pullabel Annotate
        </Link>
        <span className="row">
          <Link to="/access" className="who">
            {session.user.username} <span className="muted">on {new URL(session.cfg.forge_url).host}</span>
          </Link>
          <button type="button" onClick={signOut}>
            Sign out
          </button>
        </span>
      </header>
      <main>{children}</main>
    </SessionContext.Provider>
  );
}

// Adding MRs moved into the dataset's edit page; old links land there.
function OldAddMRs() {
  const { id } = useParams();
  return <Navigate to={`/datasets/${id}/edit#mrs`} replace />;
}
