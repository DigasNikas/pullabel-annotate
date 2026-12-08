import { useEffect, useState } from "react";
import { BackLink } from "../components/BackLink";
import { listMyGroups, listMyProjects, type GroupRef, type ProjectRef } from "../forge";
import { useSession } from "../session";
import { useTerms } from "../terms";

// Access shows who you're signed in as, on which forge, and the groups and
// projects GitLab says you belong to. All of it comes from GitLab in the
// browser; the Pullabel server doesn't keep it.
export default function Access() {
  const t = useTerms();
  const { user, cfg } = useSession();
  const host = new URL(cfg.forge_url).host;
  const [groups, setGroups] = useState<GroupRef[] | null>(null);
  const [projects, setProjects] = useState<ProjectRef[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    listMyGroups("").then(setGroups, (e) => setError(String(e)));
    listMyProjects("").then(setProjects, (e) => setError(String(e)));
  }, []);

  return (
    <>
      <BackLink />
      <h1>Your access</h1>
      <p>
        Signed in to <strong>{host}</strong> as{" "}
        <a href={`${cfg.forge_url}/${user.username}`} target="_blank" rel="noreferrer">
          @{user.username}
        </a>
        .
      </p>
      {user.admin && <p className="muted">You're an instance admin: you can see and manage every dataset.</p>}
      {error && <p className="error">{error}</p>}

      <section className="card">
        <h2>{t.name === "GitHub" ? "Organizations and teams" : "Groups"}</h2>
        <p className="muted">
          {t.name === "GitHub"
            ? "Datasets that list one of these organizations or teams include you as a rater."
            : "Datasets that list one of these groups (or a parent or subgroup of it) include you as a rater."}
        </p>
        <RefList
          items={groups?.map((g) => ({ key: g.id, label: g.full_path, href: g.web_url }))}
          empty={`You're not in any ${t.groups}.`}
        />
      </section>

      <section className="card">
        <h2>{t.Projects}</h2>
        <p className="muted">
          {t.Projects} you can see, most recently active first. These are the ones you can add to a dataset.
        </p>
        <RefList
          items={projects?.map((p) => ({ key: p.id, label: p.path_with_namespace, href: p.web_url }))}
          empty={`You can't see any ${t.projects}.`}
        />
      </section>
    </>
  );
}

const LIMIT = 100;

function RefList({ items, empty }: { items?: { key: number; label: string; href: string }[]; empty: string }) {
  if (!items) return <p className="muted">Loading…</p>;
  if (items.length === 0) return <p className="muted">{empty}</p>;
  return (
    <>
      <ul className="refs">
        {items.map((i) => (
          <li key={i.key}>
            <a href={i.href} target="_blank" rel="noreferrer">
              {i.label}
            </a>
          </li>
        ))}
      </ul>
      {items.length >= LIMIT && <p className="muted">Showing the first {LIMIT}.</p>}
    </>
  );
}
