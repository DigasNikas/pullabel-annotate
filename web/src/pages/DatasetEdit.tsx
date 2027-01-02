import { useEffect, useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { api, ApiError, type Dataset, type Member, type Part } from "../api";
import { base } from "../base";
import { BackLink } from "../components/BackLink";
import { History } from "../components/History";
import { KeyList } from "../components/KeyList";
import { addMRs, MRFinder, type MRSelection } from "../components/MRFinder";
import { Picker, type Option } from "../components/Picker";
import { RaterView } from "../components/RaterView";
import { Raters } from "../components/Raters";
import { Section } from "../components/Section";
import { getProject, getUser, listMyProjects } from "../forge";
import { useTerms } from "../terms";

// A label as it will be once saved. `saved` is how the server has it now
// (null for a label added on this page), and `used` that it wouldn't delete it.
type DraftKey = { key: string; retired: boolean; deleted: boolean; saved: { retired: boolean } | null; used?: boolean };

const draftKeys = (d: Dataset): DraftKey[] =>
  d.keys.map((k) => ({ key: k.key, retired: k.retired, deleted: false, saved: { retired: k.retired } }));

// keyChanges counts the label changes Save would send.
const keyChanges = (keys: DraftKey[]) => keys.filter((k) => (k.saved ? k.deleted || k.retired !== k.saved.retired : !k.deleted)).length;

// DatasetEdit creates a dataset (/datasets/new) or edits one (/datasets/:id/edit).
// Projects, groups and people are picked from GitLab in the browser; only
// project and user IDs and group paths are sent to the server. Nothing is
// sent until Create dataset or Save changes: the name, projects, raters,
// labels and the merge requests found all go together.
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
  const [hidden, setHidden] = useState<Part[]>([]);
  const [keys, setKeys] = useState<string[]>([""]); // new dataset
  const [editKeys, setEditKeys] = useState<DraftKey[]>([]); // existing dataset
  const [selection, setSelection] = useState<MRSelection | null>(null);
  // MRs already in the dataset, as "project/iid", so only new ones count as to add.
  const [existing, setExisting] = useState<Set<string>>(new Set());
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const { hash } = useLocation();
  useEffect(() => {
    if (hash === "#mrs" && dataset) document.getElementById("mrs")?.scrollIntoView?.({ block: "start" });
  }, [hash, dataset]);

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
            (u): Option => ({ value: String(uid), label: `@${u.username}`, hint: u.name }),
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
      setEditKeys(draftKeys(d));
      setHidden(d.hidden);
    })().catch((e) => setError(String(e)));
    // Only for the count; if it fails, the server still skips MRs it already has.
    api
      .get<{ items: { project_id: number; mr_iid: number }[] }>(`/api/datasets/${id}/items`)
      .then((r) => !cancelled && setExisting(new Set(r.items.map((k) => `${k.project_id}/${k.mr_iid}`))))
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [id]);

  const members = (): Member[] => [
    ...groups.map((g): Member => ({ kind: "group", ref: g.value })),
    ...users.map((u): Member => ({ kind: "user", ref: u.value })),
  ];
  const details = () => ({ name: name.trim(), source_project_ids: projects.map((p) => Number(p.value)), members: members(), hidden });

  // What Save would change.
  const draft = JSON.stringify([name.trim(), projects.map((p) => p.value), groups.map((g) => g.value), users.map((u) => u.value)]);
  const savedDraft = dataset
    ? JSON.stringify([
        dataset.name,
        dataset.source_project_ids.map(String),
        dataset.members.filter((m) => m.kind === "group").map((m) => m.ref),
        dataset.members.filter((m) => m.kind === "user").map((m) => m.ref),
      ])
    : null;
  const detailsDirty = editing && savedDraft !== null && draft !== savedDraft;
  const viewDirty = editing && dataset !== null && hidden.join() !== dataset.hidden.join();
  const labelChanges = editing ? keyChanges(editKeys) : 0;
  const toAdd = selection?.refs.filter((r) => !existing.has(`${r.project_id}/${r.mr_iid}`)).length ?? 0;
  const pending = [
    detailsDirty && `the name, ${t.projects} or raters`,
    viewDirty && "what raters see",
    labelChanges > 0 && `${labelChanges} label ${labelChanges === 1 ? "change" : "changes"}`,
    toAdd > 0 && `${toAdd} ${toAdd === 1 ? t.longOne : t.long} to add`,
  ].filter(Boolean) as string[];
  const dirty = pending.length > 0;

  async function create() {
    const labels = keys.map((k) => k.trim()).filter(Boolean);
    if (labels.length === 0) return setError("Add at least one label.");
    if (new Set(labels).size !== labels.length) return setError("Labels must all be different.");
    const created = await api.send<Dataset>("POST", "/api/datasets", { ...details(), keys: labels });
    if (selection) {
      try {
        await addMRs(created.id, selection);
      } catch (err) {
        setError(`The dataset was created, but adding its ${t.long} failed (${String(err)}). Add them from its edit page.`);
        navigate(`/datasets/${created.id}/edit`, { replace: true });
        return;
      }
    }
    navigate("/");
  }

  // save sends every change in order: details, then labels, then merge
  // requests (which must come from the saved projects). Each step that
  // succeeds is folded into the page, so after a failure Save retries only
  // what's left.
  async function save() {
    if (!dataset) return;
    if (detailsDirty || viewDirty) {
      const d = await api.send<Dataset>("PATCH", `/api/datasets/${dataset.id}`, details());
      if (d) setDataset(d);
    }
    const keysPath = `/api/datasets/${dataset.id}/keys`;
    let left = editKeys;
    for (const k of editKeys) {
      const path = `${keysPath}?key=${encodeURIComponent(k.key)}`;
      try {
        if (!k.saved) {
          if (k.deleted) continue;
          await api.send("POST", keysPath, { key: k.key });
          if (k.retired) await api.send("PATCH", path, { retired: true });
        } else if (k.deleted) {
          await api.send("DELETE", path);
        } else if (k.retired !== k.saved.retired) {
          await api.send("PATCH", path, { retired: k.retired });
        } else continue;
      } catch (err) {
        const used = k.deleted && err instanceof ApiError && err.code === "conflict";
        setEditKeys(left.map((x) => (used && x.key === k.key ? { ...x, deleted: false, used } : x)));
        if (err instanceof ApiError && err.code === "conflict")
          throw new Error(
            k.deleted ? `${k.key} has been used in answers, so it can't be deleted. Retire it instead.` : `${k.key} already exists.`,
            { cause: err },
          );
        throw err;
      }
      left = left.flatMap((x) => (x.key !== k.key ? [x] : k.deleted ? [] : [{ ...x, saved: { retired: x.retired } }]));
    }
    setEditKeys(left);
    if (selection && toAdd > 0) await addMRs(dataset.id, selection);
    navigate("/");
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    if (projects.length === 0) return setError(`Pick at least one ${t.project} to take ${t.long} from.`);
    setBusy(true);
    try {
      await (editing ? save() : create());
    } catch (err) {
      setError(
        err instanceof ApiError && err.code === "invalid"
          ? "Some fields are invalid. Check the values and try again."
          : err instanceof Error
            ? err.message
            : String(err),
      );
    } finally {
      setBusy(false);
    }
  }

  if (editing && !dataset && error)
    return (
      <>
        <BackLink />
        <p className="error">{error}</p>
      </>
    );

  const n = dataset?.progress.items ?? 0;

  return (
    <div className="dataset-page">
      <BackLink />
      <h1>{editing ? `Edit ${dataset?.name ?? ""}` : "New dataset"}</h1>
      <form onSubmit={submit} className="dataset-form">
        <Section title="Dataset" intro={`Its name, and the ${t.projects} its ${t.long} come from.`}>
          <label htmlFor="name">Name</label>
          <input id="name" value={name} onChange={(e) => setName(e.target.value)} required />
          <Picker
            id="projects"
            label={t.Projects}
            selected={projects}
            onChange={setProjects}
            load={async (q) => (await listMyProjects(q)).map((p) => ({ value: String(p.id), label: p.path_with_namespace }))}
            placeholder={`Search ${t.projects} you can see`}
            emptyText={`No matching ${t.projects}.`}
          />
          <p className="muted small">Members of these {t.projects} can be added as raters.</p>
        </Section>

        <Section
          id="mrs"
          title={
            editing ? (
              <>
                {t.title} <span className="count">{n} in this dataset</span>
              </>
            ) : (
              t.title
            )
          }
          intro={
            editing
              ? "Find more to add. Ones already in the dataset are left as they are."
              : "Find the merged ones to label now, or create the dataset empty and add them later."
          }
        >
          <MRFinder projects={projects.map((p) => ({ id: Number(p.value), label: p.label }))} onSelection={setSelection} />
        </Section>

        <Raters projectIds={projects.map((p) => p.value)} groups={groups} users={users} onGroups={setGroups} onUsers={setUsers} />

        {editing ? (
          <Section
            title="Labels"
            intro="Labels can't be renamed once used. Retired labels are hidden from raters and kept in the data; unused ones can be deleted."
          >
            <KeyDraftEditor keys={editKeys} onChange={setEditKeys} />
          </Section>
        ) : (
          <Section title="Labels" intro={`Raters pick one per ${t.longOne}. The order sets their keyboard shortcuts.`}>
            <KeyList value={keys} onChange={setKeys} />
          </Section>
        )}

        <RaterView hidden={hidden} onChange={setHidden} />

        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <div className={`form-actions${dirty ? " dirty" : ""}`}>
          <button className={editing && !dirty ? undefined : "primary"} type="submit" disabled={busy}>
            {editing ? "Save changes" : toAdd ? `Create dataset with ${toAdd} ${t.short}` : "Create dataset"}
          </button>
          <Link to="/" className="button">
            Cancel
          </Link>
          {editing && (
            <span className="save-state" role="status">
              {dirty ? `Unsaved changes: ${listText(pending)}.` : "Everything is saved."}
            </span>
          )}
        </div>
      </form>
      {editing && dataset && <History datasetId={dataset.id} />}
      {editing && dataset && <DeleteDataset dataset={dataset} />}
    </div>
  );
}

function listText(parts: string[]) {
  return parts.length < 2 ? parts.join("") : `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}`;
}

// KeyDraftEditor edits the labels of an existing dataset on the page; Save
// sends the changes. Labels show as the tapes raters press.
function KeyDraftEditor({ keys, onChange }: { keys: DraftKey[]; onChange: (k: DraftKey[]) => void }) {
  const [newKey, setNewKey] = useState("");
  const [error, setError] = useState<string | null>(null);

  function add() {
    const key = newKey.trim();
    if (!key) return;
    if (keys.some((k) => k.key === key && !k.deleted)) return setError(`${key} is already a label.`);
    setError(null);
    // Adding back a label marked for deletion just keeps it.
    if (keys.some((k) => k.key === key)) onChange(keys.map((k) => (k.key === key ? { ...k, deleted: false } : k)));
    else onChange([...keys, { key, retired: false, deleted: false, saved: null }]);
    setNewKey("");
  }
  const update = (key: string, f: (k: DraftKey) => DraftKey | null) =>
    onChange(keys.flatMap((k): DraftKey[] => (k.key !== key ? [k] : f(k) ? [f(k)!] : [])));

  // Shortcuts follow the order of the labels raters will be able to use.
  let shortcut = 0;
  return (
    <>
      <ol className="keylist-rows">
        {keys.map((k) => {
          const live = !k.retired && !k.deleted;
          const n = live ? ++shortcut : null;
          const changed = !k.saved || k.deleted || k.retired !== k.saved.retired;
          const note = k.deleted
            ? "will be deleted"
            : !k.saved
              ? "new"
              : k.retired !== k.saved.retired
                ? k.retired
                  ? "will be retired"
                  : "will be restored"
                : k.retired
                  ? "retired"
                  : null;
          return (
            <li key={k.key} className={k.deleted ? "deleted" : k.retired ? "retired" : undefined}>
              <span className={`tape${live ? "" : " retired"}`}>
                {n && n <= 9 && <kbd aria-hidden="true">{n}</kbd>}
                {k.key}
              </span>
              {note && <span className={`key-note${changed ? " pending" : ""}`}>{note}</span>}
              <span className="key-actions">
                {k.deleted ? (
                  <button type="button" aria-label={`Keep ${k.key}`} onClick={() => update(k.key, (x) => ({ ...x, deleted: false }))}>
                    Keep
                  </button>
                ) : (
                  <>
                    <button
                      type="button"
                      aria-label={`${k.retired ? "Restore" : "Retire"} ${k.key}`}
                      onClick={() => update(k.key, (x) => ({ ...x, retired: !x.retired }))}
                    >
                      {k.retired ? "Restore" : "Retire"}
                    </button>
                    {!k.used && (
                      <button
                        type="button"
                        aria-label={`Delete ${k.key}`}
                        onClick={() => update(k.key, (x) => (x.saved ? { ...x, deleted: true } : null))}
                      >
                        Delete
                      </button>
                    )}
                  </>
                )}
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
    </>
  );
}

// DeleteDataset removes the dataset and everything in it, after the user types
// its name back. There's no undo, so it points to the export first.
function DeleteDataset({ dataset }: { dataset: Dataset }) {
  const t = useTerms();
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
            This deletes {dataset.name} with its {n} {n === 1 ? t.one : t.short} and every answer raters gave, its labels and its history.
            It can't be undone.{" "}
            {dataset.can_export ? (
              <>
                <a href={`${base()}/api/datasets/${dataset.id}/export`}>Export the labels</a> first if you want to keep them.
              </>
            ) : (
              <>Export the labels first if you want to keep them: you can once you've finished labeling it yourself.</>
            )}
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
