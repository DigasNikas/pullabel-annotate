import { useEffect, useState, type FormEvent } from "react";
import { useTerms } from "../terms";
import { Section } from "../components/Section";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { BackLink } from "../components/BackLink";
import { api, ApiError, type Dataset, type Member } from "../api";
import { Picker, type Option } from "../components/Picker";
import { History } from "../components/History";
import { KeyList } from "../components/KeyList";
import {
  addMRs,
  MRFinder,
  type FinderProject,
  type MRSelection,
} from "../components/MRFinder";
import { Raters } from "../components/Raters";
import { getProject, getUser, listMyProjects } from "../gitlab";

// DatasetEdit creates a dataset (/datasets/new) or edits one (/datasets/:id/edit).
// Projects, groups and people are picked from GitLab in the browser; only
// project and user IDs and group paths are sent to the server. MRs are found
// here too: while creating, they're added along with the new dataset; while
// editing, the MRs section adds more.
export default function DatasetEdit() {
  const { id } = useParams();
  const navigate = useNavigate();
  const editing = Boolean(id);
  const t = useTerms();
  const [dataset, setDataset] = useState<Dataset | null>(null);
  const [name, setName] = useState("");
  const [projects, setProjects] = useState<Option[]>([]);
  const [groups, setGroups] = useState<Option[]>([]);
  const [users, setUsers] = useState<Option[]>([]);
  const [keys, setKeys] = useState<string[]>([""]);
  const [selection, setSelection] = useState<MRSelection | null>(null);
  const { hash } = useLocation();
  useEffect(() => {
    if (hash === "#mrs" && dataset)
      document.getElementById("mrs")?.scrollIntoView?.({ block: "start" });
  }, [hash, dataset]);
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
            (p): Option => ({
              value: String(pid),
              label: p.path_with_namespace,
            }),
            (): Option => ({ value: String(pid), label: `project #${pid}` }),
          ),
        ),
      );
      const userRefs = d.members
        .filter((m) => m.kind === "user")
        .map((m) => Number(m.ref));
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
      setGroups(
        d.members
          .filter((m) => m.kind === "group")
          .map((m) => ({ value: m.ref, label: m.ref })),
      );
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
        const created = await api.send<Dataset>("POST", "/api/datasets", {
          ...body,
          keys: labels,
        });
        if (selection) {
          try {
            await addMRs(created.id, selection);
          } catch (err) {
            setError(
              `The dataset was created, but adding its MRs failed (${String(err)}). Add them from its edit page.`,
            );
            navigate(`/datasets/${created.id}/edit`, { replace: true });
            return;
          }
        }
        navigate("/");
      }
    } catch (err) {
      setError(
        err instanceof ApiError && err.code === "invalid"
          ? "Some fields are invalid. Check the values and try again."
          : String(err),
      );
    } finally {
      setBusy(false);
    }
  }

  // What Save would change: the name, the projects and the raters.
  const draft = JSON.stringify([
    name.trim(),
    projects.map((p) => p.value),
    groups.map((g) => g.value),
    users.map((u) => u.value),
  ]);
  const savedDraft = dataset
    ? JSON.stringify([
        dataset.name,
        dataset.source_project_ids.map(String),
        dataset.members.filter((m) => m.kind === "group").map((m) => m.ref),
        dataset.members.filter((m) => m.kind === "user").map((m) => m.ref),
      ])
    : null;
  const dirty = editing && savedDraft !== null && draft !== savedDraft;

  return (
    <div className="dataset-page">
      <BackLink />
      <h1>{editing ? `Edit ${dataset?.name ?? ""}` : "New dataset"}</h1>
      <form onSubmit={submit} className="dataset-form">
        <Section title="Dataset" intro="Its name, and the projects its merge requests come from." applies={editing ? "save" : undefined}>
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
          <p className="muted small">Members of these projects can be added as raters.</p>
        </Section>

        {editing ? (
          dataset && (
            <AddMRsSection
              dataset={dataset}
              projects={dataset.source_project_ids.map((pid) => ({
                id: pid,
                label: projects.find((p) => p.value === String(pid))?.label ?? `project #${pid}`,
              }))}
              onChange={setDataset}
            />
          )
        ) : (
          <Section id="mrs" title={t.title} intro="Find the merged ones to label now, or create the dataset empty and add them later.">
            <MRFinder projects={projects.map((p) => ({ id: Number(p.value), label: p.label }))} onSelection={setSelection} />
          </Section>
        )}

        <Raters
          projectIds={projects.map((p) => p.value)}
          groups={groups}
          users={users}
          onGroups={setGroups}
          onUsers={setUsers}
          applies={editing ? "save" : undefined}
        />

        {editing ? (
          dataset && <KeyEditor dataset={dataset} onChange={setDataset} />
        ) : (
          <Section title="Labels" intro="Raters pick one per merge request. The order sets their keyboard shortcuts.">
            <KeyList value={keys} onChange={setKeys} />
          </Section>
        )}

        {error && <p className="error">{error}</p>}
        <div className={`form-actions${dirty ? " dirty" : ""}`}>
          <button className={editing && !dirty ? undefined : "primary"} type="submit" disabled={busy}>
            {editing ? "Save changes" : selection ? `Create dataset with ${selection.refs.length} MRs` : "Create dataset"}
          </button>
          <Link to="/" className="button">
            Cancel
          </Link>
          {editing && (
            <span className="save-state" role="status">
              {dirty ? "Unsaved changes to the name, projects or raters." : "Everything is saved."}
            </span>
          )}
        </div>
      </form>
      {editing && dataset && <History datasetId={dataset.id} />}
      {editing && dataset && <DeleteDataset dataset={dataset} />}
    </div>
  );
}

function KeyEditor({
  dataset,
  onChange,
}: {
  dataset: Dataset;
  onChange: (d: Dataset) => void;
}) {
  const [newKey, setNewKey] = useState("");
  const [error, setError] = useState<string | null>(null);
  const base = `/api/datasets/${dataset.id}/keys`;

  async function run(op: () => Promise<unknown>) {
    setError(null);
    try {
      await op();
      onChange(await api.get<Dataset>(`/api/datasets/${dataset.id}`));
    } catch (e) {
      if (e instanceof ApiError && e.code === "conflict")
        setError(
          "That label is already used (retire it instead) or already exists.",
        );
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
    <Section
      title="Labels"
      intro="Labels can't be renamed once used. Retired labels are hidden from raters and kept in the data; unused ones can be deleted."
      applies="now"
    >
      <ol className="keylist-rows">
        {dataset.keys.map((k) => {
          const n = k.retired ? null : ++shortcut;
          return (
            <li key={k.key} className={k.retired ? "retired" : undefined}>
              <span className={`tape${k.retired ? " retired" : ""}`}>
                {n && n <= 9 && <kbd aria-hidden="true">{n}</kbd>}
                {k.key}
              </span>
              {k.retired && <span className="muted small">retired</span>}
              <span className="key-actions">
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
              </span>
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
    </Section>
  );
}

// AddMRsSection adds MRs to an existing dataset, from its saved projects.
function AddMRsSection({
  dataset,
  projects,
  onChange,
}: {
  dataset: Dataset;
  projects: FinderProject[];
  onChange: (d: Dataset) => void;
}) {
  const t = useTerms();
  const [selection, setSelection] = useState<MRSelection | null>(null);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  // A new finder after each add, so the next search starts clean.
  const [round, setRound] = useState(0);
  const n = dataset.progress.items;

  async function add() {
    if (!selection) return;
    setBusy(true);
    setError(null);
    try {
      const r = await addMRs(dataset.id, selection);
      setResult(
        `Added ${r.added} MRs${r.skipped ? `, ${r.skipped} were already in the dataset` : ""}.`,
      );
      setRound((x) => x + 1);
      onChange(await api.get<Dataset>(`/api/datasets/${dataset.id}`));
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Section
      id="mrs"
      title={
        <>
          {t.title} <span className="count">{n} in this dataset</span>
        </>
      }
      intro="Find more to add. Ones already in the dataset are left as they are."
      applies="now"
    >
      <MRFinder key={round} projects={projects} onSelection={setSelection} />
      {selection && (
        <p className="finder-add">
          <button type="button" className="primary" onClick={add} disabled={busy}>
            Add {selection.refs.length} MRs
          </button>
        </p>
      )}
      {result && (
        <p role="status">
          {result} <Link to={`/datasets/${dataset.id}/label`}>Start labeling</Link>
        </p>
      )}
      {error && <p className="error">{error}</p>}
    </Section>
  );
}

// DeleteDataset removes the dataset and everything in it, after the user types
// its name back. There's no undo, so it points to the export first.
function DeleteDataset({ dataset }: { dataset: Dataset }) {
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const n = dataset.progress.items;

  async function remove() {
    setBusy(true);
    setError(null);
    try {
      await api.send("DELETE", `/api/datasets/${dataset.id}`, {
        name: dataset.name,
      });
      navigate("/", { replace: true });
    } catch (e) {
      setError(String(e));
      setBusy(false);
    }
  }

  return (
    <Section title="Delete dataset" intro="Removes it for everyone, with all its answers." tone="danger">
      {!open ? (
        <button type="button" className="danger" onClick={() => setOpen(true)}>
          Delete dataset…
        </button>
      ) : (
        <div className="confirm-delete">
          <p>
            This deletes {dataset.name} with its {n} {n === 1 ? "MR" : "MRs"} and every answer raters gave, its labels and its
            history. It can't be undone. <a href={`/api/datasets/${dataset.id}/export`}>Export the labels</a> first if you want to
            keep them.
          </p>
          <label htmlFor="confirm-name">
            Type <code>{dataset.name}</code> to confirm
          </label>
          <input id="confirm-name" autoComplete="off" spellCheck={false} value={typed} onChange={(e) => setTyped(e.target.value)} />
          <div className="row confirm-actions">
            <button type="button" className="danger solid" disabled={busy || typed !== dataset.name} onClick={remove}>
              Delete {dataset.name} for good
            </button>
            <button
              type="button"
              onClick={() => {
                setOpen(false);
                setTyped("");
              }}
            >
              Keep it
            </button>
          </div>
          {error && <p className="error">{error}</p>}
        </div>
      )}
    </Section>
  );
}
