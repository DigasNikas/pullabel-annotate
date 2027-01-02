import { BackLink } from "../components/BackLink";
import { listMyGroups, listMyProjects } from "../forge";
import { useLoad } from "../hooks";
import { useSession } from "../session";
import { useTerms } from "../terms";

// Access shows who you're signed in as, on which forge, and the groups and
// projects the forge says you belong to. All of it comes from the forge in the
// browser; the Pullabel server doesn't keep it.
export default function Access() {
  const t = useTerms();
  const { user, cfg } = useSession();
  const host = new URL(cfg.forge_url).host;
  const groupList = useLoad(() => listMyGroups(""), []);
  const projectList = useLoad(() => listMyProjects(""), []);
  const groups = groupList.data ?? null;
  const projects = projectList.data ?? null;
  const error = groupList.error ?? projectList.error;
  const nested = cfg.forge === "gitlab"; // groups there have subgroups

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
      {user.admin && <p className="muted">You're an admin here: you can see and manage every dataset on {cfg.name}.</p>}
      {error && <p className="error">{error}</p>}

      <section className="card">
        <h2>{nested ? "Groups" : "Organizations and teams"}</h2>
        <p className="muted">
          {nested
            ? "Datasets that list one of these groups (or a parent or subgroup of it) include you as a rater."
            : "Datasets that list one of these organizations or teams include you as a rater."}
        </p>
        <RefList
          items={groups?.map((g) => ({ key: g.id, label: g.full_path, href: g.web_url }))}
          empty={`You're not in any ${t.groups}.`}
        />
      </section>

      <section className="card">
        <h2>{t.Projects}</h2>
        <p className="muted">{t.Projects} you can see, most recently active first. These are the ones you can add to a dataset.</p>
        <RefList
          items={projects?.map((p) => ({ key: p.id, label: p.path_with_namespace, href: p.web_url }))}
          empty={`You can't see any ${t.projects}.`}
        />
      </section>
    </>
  );
}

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
      {/* The forges give full pages of 50 or 100: then there may be more. */}
      {items.length % 50 === 0 && <p className="muted">Showing the first {items.length}.</p>}
    </>
  );
}
