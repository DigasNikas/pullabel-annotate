import { useEffect, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { base } from "../base";
import { getConfig } from "../config";
import { callbackAddress, completeLogin } from "../oauth";
import { explainSignInError } from "../signinErrors";

// CallbackAtRoot is where every forge sends people back to. The page there is
// no forge's and may not connect to one, so it goes on to the same page under
// the forge that sign-in started from.
export function CallbackAtRoot() {
  const { search } = useLocation();
  useEffect(() => location.replace(callbackAddress(search)), [search]);
  return <p className="muted">Finishing sign-in…</p>;
}

export default function Callback() {
  const navigate = useNavigate();
  const [error, setError] = useState<string | null>(null);
  const started = useRef(false);

  useEffect(() => {
    // StrictMode runs effects twice in development; the code can only be exchanged once.
    if (started.current) return;
    started.current = true;
    let forge: string | undefined;
    getConfig()
      .then((cfg) => {
        forge = cfg.forge;
        return completeLogin(cfg, location.search);
      })
      .then((returnTo) => navigate(returnTo, { replace: true }))
      .catch((e) => setError(explainSignInError(e, forge)));
  }, [navigate]);

  if (error)
    return (
      <main>
        <p className="error">{error}</p>
        <a href={`${base()}/`}>Try again</a>
      </main>
    );
  return <p className="muted">Finishing sign-in…</p>;
}
