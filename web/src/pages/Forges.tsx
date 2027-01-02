import { GitBranch, GithubLogo, GitlabLogo } from "@phosphor-icons/react";
import { listForges } from "../api";
import { command } from "../base";
import { useLoad } from "../hooks";

const logos: Record<string, typeof GitBranch> = { gitlab: GitlabLogo, github: GithubLogo };

// Forges is the page at the root, to choose which forge to work on. With only
// one, the server skips it unless the address asks for it: /?choose.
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
        ) : forges.length === 0 ? (
          <p>
            No forge is set up yet. Whoever runs this server can add one with: <code>{command()} forge add</code>
          </p>
        ) : (
          <>
            <h1>Choose a forge</h1>
            <ul>
              {forges.map((f) => {
                const Logo = logos[f.kind] ?? GitBranch;
                return (
                  <li key={f.slug}>
                    <a href={`/${f.slug}/`}>
                      <Logo size={24} aria-hidden="true" />
                      <span>
                        <strong>{f.name}</strong> <span className="muted">{f.host}</span>
                      </span>
                    </a>
                  </li>
                );
              })}
            </ul>
          </>
        )}
      </main>
    </>
  );
}
