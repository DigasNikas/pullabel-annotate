import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { getConfig } from "../config";
import { completeLogin } from "../oauth";
import { explainSignInError } from "../signinErrors";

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
        <a href="/">Try again</a>
      </main>
    );
  return <p className="muted">Finishing sign-in…</p>;
}
