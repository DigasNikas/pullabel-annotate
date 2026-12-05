import { useEffect, useState, type FormEvent } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { api, ApiError, type Dataset, type Member } from "../api";
import { findUser, getProject, getUser } from "../gitlab";

const lines = (s: string) =>
  s
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);

// DatasetEdit creates a dataset (/datasets/new) or edits one (/datasets/:id/edit).
// Project paths and usernames are resolved to numeric IDs in the browser; only
// the IDs are sent to the server.
export default function DatasetEdit() {
  const { id } = useParams();
  const navigate = useNavigate();
  const editing = Boolean(id);
  const [dataset, setDataset] = useState<Dataset | null>(null);
  const [name, setName] = useState("");
  const [raters, setRaters] = useState("1");
  const [excludeAuthors, setExcludeAuthors] = useState(true);
  const [projects, setProjects] = useState("");
  const [groups, setGroups] = useState("");
  const [users, setUsers] = useState("");
  const [keys, setKeys] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!id) return;
    let cancelled = false;
    (async () => {
      const d = await api.get<Dataset>(`/api/datasets/${id}`);
      const paths = await Promise.all(
        d.source_project_ids.map((pid) => getProject(pid).then((p) => p.path_with_namespace, () => `project #${pid}`)),
      );
      const userRefs = d.members.filter((m) => m.kind === "user").map((m) => Number(m.ref));
      const usernames = await Promise.all(userRefs.map((uid) => getUser(uid).then((u) => u.username, () => `#${uid}`)));
      if (cancelled) return;
      setDataset(d);
      setName(d.name);
      setRaters(String(d.raters_per_mr));
      setExcludeAuthors(d.exclude_authors);
      setProjects(paths.join("\n"));
      setGroups(d.members.filter((m) => m.kind === "group").map((m) => m.ref).join("\n"));
      setUsers(usernames.join("\n"));
    })().catch((e) => setError(String(e)));
    return () => {
      cancelled = true;
    };
  }, [id]);

  async function resolve(): Promise<{ sources: number[]; members: Member[] } | null> {
    const sources: number[] = [];
    for (const p of lines(projects)) {
      const known = p.match(/^project #(\d+)$/);
      if (known) {
        sources.push(Number(known[1]));
        continue;
      }
      try {
        sources.push((await getProject(p)).id);
      } catch {
        setError(`Can't find project "${p}" on GitLab, or you don't have access to it.`);
        return null;
      }
    }
    const members: Member[] = lines(groups).map((g) => ({ kind: "group", ref: g }));
    for (const u of lines(users)) {
      const known = u.match(/^#(\d+)$/);
      const found = known ? { id: Number(known[1]) } : await findUser(u.replace(/^@/, ""));
      if (!found) {
        setError(`Can't find user "${u}" on GitLab.`);
        return null;
      }
      members.push({ kind: "user", ref: String(found.id) });
    }
    return { sources, members };
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const r = await resolve();
      if (!r) return;
      const body = {
        name: name.trim(),
        raters_per_mr: Number(raters),
        exclude_authors: excludeAuthors,
        source_project_ids: r.sources,
        members: r.members,
      };
      if (editing) {
        await api.send("PATCH", `/api/datasets/${id}`, body);
        navigate(`/`);
      } else {
        await api.send("POST", "/api/datasets", { ...body, keys: lines(keys) });
        navigate("/");
      }
    } catch (err) {
      setError(err instanceof ApiError && err.code === "invalid" ? "Some fields are invalid. Check the values and try again." : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <h1>{editing ? `Edit ${dataset?.name ?? ""}` : "New dataset"}</h1>
      <form onSubmit={submit}>
        <label htmlFor="name">Name</label>
        <input id="name" value={name} onChange={(e) => setName(e.target.value)} required />

        <label htmlFor="raters">Raters per MR</label>
        <input id="raters" type="number" min={1} max={50} value={raters} onChange={(e) => setRaters(e.target.value)} />

        <label>
          <input type="checkbox" checked={excludeAuthors} onChange={(e) => setExcludeAuthors(e.target.checked)} /> Authors don't
          label their own MRs
        </label>

        <label htmlFor="projects">Projects (one path per line)</label>
        <textarea id="projects" rows={3} value={projects} onChange={(e) => setProjects(e.target.value)} placeholder="acme/api" />

        <label htmlFor="groups">Groups (one full path per line)</label>
        <textarea id="groups" rows={2} value={groups} onChange={(e) => setGroups(e.target.value)} placeholder="acme/platform" />

        <label htmlFor="users">Users (one username per line)</label>
        <textarea id="users" rows={2} value={users} onChange={(e) => setUsers(e.target.value)} />

        {!editing && (
          <>
            <label htmlFor="keys">Label keys (one per line)</label>
            <textarea id="keys" rows={4} value={keys} onChange={(e) => setKeys(e.target.value)} placeholder={"One key per line, for example:\nlow\nmedium\nhigh"} />
          </>
        )}

        {error && <p className="error">{error}</p>}
        <p>
          <button className="primary" type="submit" disabled={busy}>
            {editing ? "Save" : "Create dataset"}
          </button>
        </p>
      </form>
      {editing && dataset && <KeyEditor dataset={dataset} onChange={setDataset} />}
    </>
  );
}

function KeyEditor({ dataset, onChange }: { dataset: Dataset; onChange: (d: Dataset) => void }) {
  const [newKey, setNewKey] = useState("");
  const [error, setError] = useState<string | null>(null);
  const base = `/api/datasets/${dataset.id}/keys`;

  async function run(op: () => Promise<unknown>) {
    setError(null);
    try {
      await op();
      onChange(await api.get<Dataset>(`/api/datasets/${dataset.id}`));
    } catch (e) {
      if (e instanceof ApiError && e.code === "conflict") setError("That key is already used (it can be retired instead) or already exists.");
      else setError(String(e));
    }
  }

  return (
    <section className="card">
      <h2>Label keys</h2>
      <p className="muted">Keys can't be renamed once used. Retired keys are hidden from raters and kept in the data.</p>
      <table>
        <tbody>
          {dataset.keys.map((k) => (
            <tr key={k.key}>
              <td>{k.retired ? <s>{k.key}</s> : k.key}</td>
              <td className="row">
                <button onClick={() => run(() => api.send("PATCH", `${base}/${encodeURIComponent(k.key)}`, { retired: !k.retired }))}>
                  {k.retired ? "Restore" : "Retire"}
                </button>
                <button onClick={() => run(() => api.send("DELETE", `${base}/${encodeURIComponent(k.key)}`))}>Delete</button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="row">
        <input aria-label="New key" value={newKey} onChange={(e) => setNewKey(e.target.value)} />
        <button
          onClick={() =>
            run(async () => {
              await api.send("POST", base, { key: newKey });
              setNewKey("");
            })
          }
          disabled={!newKey.trim()}
        >
          Add key
        </button>
      </div>
      {error && <p className="error">{error}</p>}
    </section>
  );
}
