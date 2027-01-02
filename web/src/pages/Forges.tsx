import { listForges } from "../api";
import { ForgeLogo } from "../components/ForgeLogo";
import { useLoad } from "../hooks";

// Forges is the page at the root, to choose which forge to work on. With only
// one, the server skips it unless the address asks for it: /?choose. With none,
// it always does.
export default function Forges() {
  const { data: forges, error } = useLoad(listForges, []);
  return (
    <>
      <header className="top">
        <span className="brand">Pullabel Annotate</span>
      </header>
      <main className="forges">
        {error ? (
          <p className="error">Couldn't load the forges: {error}</p>
        ) : !forges ? (
          <p className="muted">Loading…</p>
        ) : (
          <>
            <h1>Choose a forge</h1>
            <ul>
              {forges.map((f) => (
                <li key={f.slug}>
                  <a href={`/${f.slug}/`}>
                    <ForgeLogo kind={f.kind} />
                    <span>
                      <strong>{f.name}</strong> <span className="muted">{f.host}</span>
                    </span>
                  </a>
                </li>
              ))}
            </ul>
          </>
        )}
      </main>
    </>
  );
}
