import { useCallback, useEffect, useRef, useState } from "react";
import { Link, Navigate, Route, Routes, useLocation, useNavigate } from "react-router-dom";
import { admin, explain } from "../admin";
import { Unauthenticated } from "../api";
import { command } from "../base";
import { ForgeLogo } from "../components/ForgeLogo";
import { useLoad } from "../hooks";
import { EditForge, NewForge } from "./AdminForge";

// Loads is what the pages here load their data through. When there's no
// session, the page makes way for how to get one.
export type Loads = <T>(asked: Promise<T>) => Promise<T>;

// Admin is where whoever runs this server manages its forges. They get in with
// a link that a command prints, /admin#<token>.
export default function Admin() {
  const { hash, pathname } = useLocation();
  const navigate = useNavigate();
  // Nobody knows whether there's a session until something is loaded.
  const [session, setSession] = useState<"opening" | "unknown" | "open" | "none">(hash ? "opening" : "unknown");
  // Why the last link, or signing out, didn't work.
  const [error, setError] = useState<unknown>(null);
  const opened = useRef("");

  useEffect(() => {
    const token = hash.slice(1);
    // StrictMode runs effects twice in development, and a link works once.
    if (token === opened.current) return;
    opened.current = token;
    if (!token) return;
    setSession("opening");
    setError(null);
    navigate(pathname, { replace: true }); // out of the address bar
    // If it doesn't open, this browser may be signed in all the same: the page
    // finds out.
    admin
      .open(token)
      .catch(setError)
      .finally(() => setSession("unknown"));
  }, [hash, pathname, navigate]);

  const loads: Loads = useCallback(async (asked) => {
    try {
      const data = await asked;
      setSession("open");
      setError(null);
      return data;
    } catch (e) {
      if (e instanceof Unauthenticated) setSession("none");
      throw e;
    }
  }, []);

  async function signOut() {
    try {
      await admin.signOut();
    } catch (e) {
      // A session that had ended already is as good as signed out.
      if (!(e instanceof Unauthenticated)) return setError(e);
    }
    setError(null);
    setSession("none");
  }

  return (
    <>
      <header className="top">
        <span className="place">
          {/* Not a Link: the server knows where the start page leads. */}
          <a href="/" className="brand">
            Pullabel Annotate
          </a>
          <span className="forge">Admin</span>
        </span>
        {session === "open" && (
          <button type="button" onClick={signOut}>
            Sign out
          </button>
        )}
      </header>
      <main>
        {session === "opening" ? (
          <p className="muted">Opening the link…</p>
        ) : session === "none" ? (
          <GetIn error={error} />
        ) : (
          <>
            {session === "open" && error !== null && (
              <p className="error" role="alert">
                {explain(error)}
              </p>
            )}
            <Routes>
              <Route index element={<ForgeList loads={loads} />} />
              <Route path="new" element={<NewForge loads={loads} />} />
              <Route path="edit/:slug" element={<EditForge loads={loads} />} />
              <Route path="*" element={<Navigate to="/admin" replace />} />
            </Routes>
          </>
        )}
      </main>
    </>
  );
}

// GetIn says how to make a link. error is why the last one didn't work, if
// there was one.
function GetIn({ error }: { error: unknown }) {
  const refused = error instanceof Unauthenticated;
  return (
    <div className="admin-in">
      <h1>Admin</h1>
      {error !== null && !refused ? (
        <p className="error" role="alert">
          {explain(error)}
        </p>
      ) : (
        <p>
          {refused && "That link has been used, or is more than 10 minutes old. "}
          The forges people sign in with are set up here, by whoever runs this server. Run this where it runs, and open the link it prints:{" "}
          <code>{command()} admin</code>
        </p>
      )}
    </div>
  );
}

function ForgeList({ loads }: { loads: Loads }) {
  const { data: forges, error } = useLoad(() => loads(admin.forges()), [], explain);
  if (error) return <p className="error">Couldn't load the forges: {error}</p>;
  if (!forges) return <p className="muted">Loading…</p>;
  const add = (
    <Link to="/admin/new" className="button primary">
      + Add forge
    </Link>
  );
  return (
    <>
      <div className="row spread">
        <h1>Forges</h1>
        {/* With none, the button is below. */}
        {forges.length > 0 && add}
      </div>
      {forges.length === 0 ? (
        <div className="card empty">
          <h2>No forges yet</h2>
          <p className="muted">Add the GitLab, GitHub, Gitea or Forgejo that people sign in with.</p>
          {add}
        </div>
      ) : (
        <ul className="admin-forges">
          {forges.map((f) => (
            <li key={f.slug}>
              <ForgeLogo kind={f.kind} />
              <span>
                <strong>{f.name}</strong> <span className="muted">{new URL(f.url).host}</span>
              </span>
              <a href={f.address}>{f.address}</a>
              <Link to={`/admin/edit/${f.slug}`} className="button" aria-label={`Edit ${f.name}`}>
                Edit
              </Link>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
