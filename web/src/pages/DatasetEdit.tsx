import { useEffect, useState, type FormEvent } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { api, ApiError, type Dataset, type Member } from "../api";
import { Picker, type Option } from "../components/Picker";
import { History } from "../components/History";
import { KeyList } from "../components/KeyList";
import { Raters } from "../components/Raters";
import { getProject, getUser, listMyProjects } from "../gitlab";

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
  const [keys, setKeys] = useState<string[]>([""]);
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

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    if (projects.length === 0) {
      setError("Pick at least one project to take MRs from.");
      return;
    }
    const labels = keys.map((k) => k.trim()).filter(Boolean);
    if (!editing && labels.length === 0) {
      setError("Add at least one label.");
      return;
    }
    if (!editing && new Set(labels).size !== labels.length) {
      setError("Labels must all be different.");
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
        await api.send("POST", "/api/datasets", { ...body, keys: labels });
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
        <p className="muted">MRs are taken from these projects. Their members can be added as raters below.</p>

        <Raters
          projectIds={projects.map((p) => p.value)}
          groups={groups}
          users={users}
          onGroups={setGroups}
          onUsers={setUsers}
        />

        {!editing && (
          <section className="labels">
            <h2>Labels</h2>
            <p className="muted">Raters pick one label per MR. The order sets their keyboard shortcuts.</p>
            <KeyList value={keys} onChange={setKeys} />
          </section>
        )}

        {error && <p className="error">{error}</p>}
        <p>
          <button className="primary" type="submit" disabled={busy}>
            {editing ? "Save" : "Create dataset"}
          </button>
        </p>
      </form>
      {editing && dataset && <KeyEditor dataset={dataset} onChange={setDataset} />}
      {editing && dataset && <History datasetId={dataset.id} />}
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
      if (e instanceof ApiError && e.code === "conflict") setError("That label is already used (retire it instead) or already exists.");
      else setError(String(e));
    }
  }

  function add() {
    const key = newKey.trim();
    if (!key) return;
    run(async () => {
      await api.send("POST", base, { key });
      setNewKey("");
    });
  }

  // Shortcuts follow the order of the labels raters can still use.
  let shortcut = 0;
  return (
    <section className="labels">
      <h2>Labels</h2>
      <p className="muted">
        Labels can't be renamed once used. Retired labels are hidden from raters and kept in the data; unused labels can be deleted.
      </p>
      <ol className="keylist-rows">
        {dataset.keys.map((k) => {
          const n = k.retired ? null : ++shortcut;
          return (
            <li key={k.key} className={k.retired ? "retired" : undefined}>
              <kbd aria-hidden="true">{n && n <= 9 ? n : " "}</kbd>
              <span className="key-name">{k.key}</span>
              {k.retired && <span className="muted">retired</span>}
              <button
                type="button"
                aria-label={`${k.retired ? "Restore" : "Retire"} ${k.key}`}
                onClick={() => run(() => api.send("PATCH", `${base}/${encodeURIComponent(k.key)}`, { retired: !k.retired }))}
              >
                {k.retired ? "Restore" : "Retire"}
              </button>
              <button
                type="button"
                aria-label={`Delete ${k.key}`}
                onClick={() => run(() => api.send("DELETE", `${base}/${encodeURIComponent(k.key)}`))}
              >
                Delete
              </button>
            </li>
          );
        })}
      </ol>
      <div className="row">
        <input
          aria-label="New label"
          placeholder="New label"
          maxLength={64}
          value={newKey}
          onChange={(e) => setNewKey(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              add();
            }
          }}
        />
        <button type="button" onClick={add} disabled={!newKey.trim()}>
          + Add label
        </button>
      </div>
      {error && <p className="error">{error}</p>}
    </section>
  );
}
