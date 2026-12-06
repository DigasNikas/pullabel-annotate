import { useEffect, useState, type FormEvent } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { api, ApiError, type Dataset, type Member } from "../api";
import { Picker, type Option } from "../components/Picker";
import { getProject, getUser, listMembers, listMyGroups, listMyProjects } from "../gitlab";

const lines = (s: string) =>
  s
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);

// DatasetEdit creates a dataset (/datasets/new) or edits one (/datasets/:id/edit).
// Projects, groups and people are picked from GitLab in the browser; only
// project and user IDs and group paths are sent to the server.
export default function DatasetEdit() {
  const { id } = useParams();
  const navigate = useNavigate();
  const editing = Boolean(id);
  const [dataset, setDataset] = useState<Dataset | null>(null);
  const [name, setName] = useState("");
  const [projects, setProjects] = useState<Option[]>([]);
  const [groups, setGroups] = useState<Option[]>([]);
  const [users, setUsers] = useState<Option[]>([]);
  const [keys, setKeys] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!id) return;
    let cancelled = false;
    (async () => {
      const d = await api.get<Dataset>(`/api/datasets/${id}`);
      // Show names for the stored IDs; fall back to the ID if GitLab won't say.
      const projectOpts = await Promise.all(
        d.source_project_ids.map((pid) =>
          getProject(pid).then(
            (p): Option => ({ value: String(pid), label: p.path_with_namespace }),
            (): Option => ({ value: String(pid), label: `project #${pid}` }),
          ),
        ),
      );
      const userRefs = d.members.filter((m) => m.kind === "user").map((m) => Number(m.ref));
      const userOpts = await Promise.all(
        userRefs.map((uid) =>
          getUser(uid).then(
            (u): Option => ({ value: String(uid), label: `@${u.username}` }),
            (): Option => ({ value: String(uid), label: `user #${uid}` }),
          ),
        ),
      );
      if (cancelled) return;
      setDataset(d);
      setName(d.name);
      setProjects(projectOpts);
      setGroups(d.members.filter((m) => m.kind === "group").map((m) => ({ value: m.ref, label: m.ref })));
      setUsers(userOpts);
    })().catch((e) => setError(String(e)));
    return () => {
      cancelled = true;
    };
  }, [id]);

  // People to offer: members of the picked projects and groups, each listed once.
  async function loadPeople(q: string): Promise<Option[]> {
    const sources = [
      ...projects.map((p) => ({ kind: "project" as const, ref: p.value })),
      ...groups.map((g) => ({ kind: "group" as const, ref: g.value })),
    ];
    const lists = await Promise.all(sources.map((s) => listMembers(s, q)));
    const seen = new Set<number>();
    const out: Option[] = [];
    for (const u of lists.flat()) {
      if (seen.has(u.id)) continue;
      seen.add(u.id);
      out.push({ value: String(u.id), label: `@${u.username}`, hint: u.name });
    }
    return out.sort((a, b) => a.label.localeCompare(b.label));
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    if (projects.length === 0) {
      setError("Pick at least one project to take MRs from.");
      return;
    }
    setBusy(true);
    try {
      const members: Member[] = [
        ...groups.map((g): Member => ({ kind: "group", ref: g.value })),
        ...users.map((u): Member => ({ kind: "user", ref: u.value })),
      ];
      const body = {
        name: name.trim(),
        source_project_ids: projects.map((p) => Number(p.value)),
        members,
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



        <Picker
          id="projects"
          label="Projects"
          selected={projects}
          onChange={setProjects}
          load={async (q) => (await listMyProjects(q)).map((p) => ({ value: String(p.id), label: p.path_with_namespace }))}
          placeholder="Search projects you're a member of"
          emptyText="No matching projects you're a member of."
        />
        <p className="muted">MRs are taken from these projects.</p>

        <Picker
          id="groups"
          label="Groups"
          selected={groups}
          onChange={setGroups}
          load={async (q) => (await listMyGroups(q)).map((g) => ({ value: g.full_path, label: g.full_path }))}
          placeholder="Search your groups"
          emptyText="No matching groups you belong to."
        />
        <Picker
          id="people"
          label="People"
          selected={users}
          onChange={setUsers}
          load={loadPeople}
          placeholder="Members of the projects and groups above"
          emptyText={
            projects.length + groups.length === 0
              ? "Pick a project or group first: people come from their members."
              : "No matching members."
          }
        />
        <p className="muted">Everyone in these groups (and their subgroups) and these people labels every MR once. You can always label datasets you own.</p>

        {!editing && (
          <>
            <label htmlFor="keys">Label keys (one per line)</label>
            <textarea id="keys" rows={4} value={keys} onChange={(e) => setKeys(e.target.value)} placeholder="One key per line, e.g. low" />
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
