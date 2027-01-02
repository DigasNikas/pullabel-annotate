import { useEffect, useRef, useState, type ReactNode } from "react";
import { Link, Route, Routes, useLocation, useNavigate } from "react-router-dom";
import { api, listForges, setUnauthenticatedHandler, Unauthenticated, type User } from "./api";
import { base } from "./base";
import { BackLink } from "./components/BackLink";
import { getConfig } from "./config";
import { setUnauthorizedHandler } from "./forge";
import { clearForgeToken, forgeToken, forgetForgeToken, startLogin } from "./oauth";
import Access from "./pages/Access";
import Admin from "./pages/Admin";
import Callback, { CallbackAtRoot } from "./pages/Callback";
import DatasetEdit from "./pages/DatasetEdit";
import Datasets from "./pages/Datasets";
import Forges from "./pages/Forges";
import Home from "./pages/Home";
import Label from "./pages/Label";
import Mine from "./pages/Mine";
import Progress from "./pages/Progress";
import SignIn from "./pages/SignIn";
import { SessionContext, type SessionValue } from "./session";

export default function App() {
  // The public website is the home page alone. An install doesn't have it.
  if (import.meta.env.VITE_WEBSITE) return <Home />;
  // At the root, the page is no forge's.
  if (!base())
    return (
      <Routes>
        <Route path="/callback" element={<CallbackAtRoot />} />
        <Route path="/admin/*" element={<Admin />} />
        <Route path="/" element={<Forges />} />
        <Route path="*" element={<NoForge />} />
      </Routes>
    );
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
      <Route path="/datasets/:id/label" element={<Label />} />
      <Route path="/datasets/:id/mine" element={<Mine />} />
      <Route path="/datasets/:id/progress" element={<Progress />} />
      <Route path="*" element={<NoPage />} />
    </Routes>
  );
}

function NoPage() {
  return (
    <>
      <BackLink />
      <h1>There's no page here</h1>
      <p className="muted">The link may be old, or have a typo in it.</p>
    </>
  );
}

// NoForge is for an address at the root that isn't a forge's.
function NoForge() {
  return (
    <>
      <header className="top">
        <span className="brand">Pullabel Annotate</span>
      </header>
      <main>
        <h1>There's no page here</h1>
        <p className="muted">The link may be old, or have a typo in it.</p>
        {/* Not a Link: the server knows whether that's a choice of forges or the only one. */}
        <a href="/">Go to the start page</a>
      </main>
    </>
  );
}

// SignedIn loads the current user, or sends the browser through the forge's
// sign-in and back to the page it was on.
export function SignedIn({ children }: { children: ReactNode }) {
  const location = useLocation();
  const navigate = useNavigate();
  const here = useRef(location);
  here.current = location;
  const [session, setSession] = useState<SessionValue | null>(null);
  const [error, setError] = useState<string | null>(null);
  // Whether there are other forges to go to.
  const [others, setOthers] = useState(false);
  const redirecting = useRef(false);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      const cfg = await getConfig();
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
        clearForgeToken(cfg);
        signIn();
      });
      setUnauthenticatedHandler(signIn);
      const { user } = await api.get<{ user: User }>("/api/me");
      // The session cookie is shared across tabs but the GitLab token is kept
      // per tab: a new tab needs to sign in before it can read GitLab. On
      // GitLab.com that shows GitLab's "Authorize" screen each time, because
      // GitLab only skips it for confidential or instance-trusted apps.
      if (!forgeToken(cfg)) {
        signIn();
        return;
      }
      if (cancelled) return;
      setSession({ user, cfg });
      // The page works without the list: then there's no link to it.
      const forges = await listForges().catch(() => []);
      if (!cancelled) setOthers(forges.length > 1);
    })().catch((e) => {
      if (!(e instanceof Unauthenticated) && !cancelled) setError(String(e));
    });
    return () => {
      cancelled = true;
    };
    // Only on first mount: navigation inside the app keeps the session.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (error) return <p className="error">Couldn't load Pullabel: {error}</p>;
  if (!session) return <p className="muted">Signing in…</p>;
  const { user, cfg } = session;

  async function signOut() {
    // Requests still in flight will fail with 401; don't let them start sign-in.
    redirecting.current = true;
    await Promise.all([api.send("DELETE", "/api/session").catch(() => {}), forgetForgeToken(cfg)]);
    // The sign-in page waits for a click. Any other would start sign-in, and a
    // forge that trusts Pullabel would sign them straight back in.
    navigate("/signin", { replace: true });
  }

  return (
    <SessionContext.Provider value={session}>
      <header className="top">
        <span className="place">
          <Link to="/" className="brand">
            Pullabel Annotate
          </Link>
          {others ? (
            <a href="/?choose" className="forge">
              {cfg.name}
            </a>
          ) : (
            <span className="forge">{cfg.name}</span>
          )}
        </span>
        <span className="row">
          <Link to="/access" className="who">
            {user.username} <span className="muted">on {new URL(cfg.forge_url).host}</span>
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
