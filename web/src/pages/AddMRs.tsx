import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api, type Dataset, type ItemRef } from "../api";
import { getProject, listMergedMRs, type MergedMR } from "../gitlab";
import { sampleAll, sampleRandom } from "../sampling";

// The server takes up to 10,000 MRs per request; one request makes one
// history entry, so most imports show as a single line.
const CHUNK = 10000;

// How the MRs were found, sent along for the dataset's history.
type Search = {
  project_ids: number[];
  merged_after?: string;
  merged_before?: string;
  target_branch?: string;
};

type Source = { id: number; label: string; selected: boolean };

// AddMRs finds merged MRs in the browser and sends only their references
// (project ID, IID, merge SHA) to the server.
export default function AddMRs() {
  const { id } = useParams();
  const [dataset, setDataset] = useState<Dataset | null>(null);
  const [sources, setSources] = useState<Source[]>([]);
  const [mergedAfter, setMergedAfter] = useState("");
  const [mergedBefore, setMergedBefore] = useState("");
  const [targetBranch, setTargetBranch] = useState("");
  const [found, setFound] = useState<MergedMR[] | null>(null);
  // Some imported or very old MRs have no commit SHA; they can't be labeled.
  const [noSha, setNoSha] = useState(0);
  // The search that produced `found`, as it was when the user clicked Find.
  const [search, setSearch] = useState<Search | null>(null);
  const [sampling, setSampling] = useState<"all" | "random">("all");
  const [howMany, setHowMany] = useState("100");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    (async () => {
      const d = await api.get<Dataset>(`/api/datasets/${id}`);
      const labels = await Promise.all(
        d.source_project_ids.map((pid) => getProject(pid).then((p) => p.path_with_namespace, () => `project #${pid}`)),
      );
      setDataset(d);
      setSources(d.source_project_ids.map((pid, i) => ({ id: pid, label: labels[i], selected: true })));
    })().catch((e) => setError(String(e)));
  }, [id]);

  async function find() {
    setBusy(true);
    setError(null);
    setResult(null);
    try {
      const filter = { mergedAfter: mergedAfter || undefined, mergedBefore: mergedBefore || undefined, targetBranch: targetBranch || undefined };
      const lists = await Promise.all(sources.filter((s) => s.selected).map((s) => listMergedMRs(s.id, filter)));
      const all = lists.flat();
      const usable = all.filter((m) => m.merge_sha);
      setFound(usable);
      setNoSha(all.length - usable.length);
      setSearch({
        project_ids: sources.filter((s) => s.selected).map((s) => s.id),
        ...(filter.mergedAfter && { merged_after: filter.mergedAfter }),
        ...(filter.mergedBefore && { merged_before: filter.mergedBefore }),
        ...(filter.targetBranch && { target_branch: filter.targetBranch }),
      });
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }

  const count = found ? (sampling === "all" ? found.length : Math.min(Number(howMany) || 0, found.length)) : 0;

  async function add() {
    if (!found) return;
    setBusy(true);
    setError(null);
    try {
      const picked = sampling === "all" ? sampleAll(found) : sampleRandom(found, count);
      const refs: ItemRef[] = picked.map((m) => ({ project_id: m.project_id, mr_iid: m.iid, merge_sha: m.merge_sha, sampled_by: sampling }));
      let added = 0;
      let skipped = 0;
      const parts = Math.ceil(refs.length / CHUNK);
      const how = {
        ...search,
        sampling,
        ...(sampling === "random" && { requested: count }),
        found: found.length,
        without_sha: noSha,
      };
      for (let i = 0; i < refs.length; i += CHUNK) {
        const part = parts > 1 ? { part: i / CHUNK + 1, parts } : {};
        const r = await api.send<{ added: number; skipped: number }>("POST", `/api/datasets/${id}/items`, {
          items: refs.slice(i, i + CHUNK),
          search: { ...how, ...part },
        });
        added += r.added;
        skipped += r.skipped;
      }
      setResult(`Added ${added} MRs${skipped ? `, ${skipped} were already in the dataset` : ""}.`);
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }

  if (!dataset) return error ? <p className="error">{error}</p> : <p className="muted">Loading…</p>;

  return (
    <>
      <h1>Add MRs to {dataset.name}</h1>
      <fieldset>
        <legend>Projects</legend>
        {sources.map((s) => (
          <label key={s.id}>
            <input
              type="checkbox"
              checked={s.selected}
              onChange={() => setSources((all) => all.map((x) => (x.id === s.id ? { ...x, selected: !x.selected } : x)))}
            />{" "}
            {s.label}
          </label>
        ))}
      </fieldset>
      <div className="row">
        <div>
          <label htmlFor="after">Merged after</label>
          <input id="after" type="date" value={mergedAfter} onChange={(e) => setMergedAfter(e.target.value)} />
        </div>
        <div>
          <label htmlFor="before">Merged before</label>
          <input id="before" type="date" value={mergedBefore} onChange={(e) => setMergedBefore(e.target.value)} />
        </div>
        <div>
          <label htmlFor="branch">Target branch</label>
          <input id="branch" value={targetBranch} onChange={(e) => setTargetBranch(e.target.value)} placeholder="any" />
        </div>
      </div>
      <p>
        <button onClick={find} disabled={busy || !sources.some((s) => s.selected)}>
          Find merged MRs
        </button>
      </p>

      {found && (
        <section className="card">
          <p>{found.length} merged MRs found.</p>
          {noSha > 0 && (
            <p className="muted">
              {noSha === 1 ? "1 MR has" : `${noSha} MRs have`} no commit SHA on GitLab and {noSha === 1 ? "was" : "were"} left out.
            </p>
          )}
          <div className="row">
            <div>
              <label htmlFor="sampling">Sampling</label>
              <select id="sampling" value={sampling} onChange={(e) => setSampling(e.target.value as "all" | "random")}>
                <option value="all">All of them</option>
                <option value="random">Random sample</option>
              </select>
            </div>
            {sampling === "random" && (
              <div>
                <label htmlFor="howmany">How many</label>
                <input id="howmany" type="number" min={1} value={howMany} onChange={(e) => setHowMany(e.target.value)} />
              </div>
            )}
          </div>
          <p>
            <button className="primary" onClick={add} disabled={busy || count === 0}>
              Add {count} MRs
            </button>
          </p>
        </section>
      )}
      {result && (
        <p>
          {result} <Link to={`/datasets/${id}/label`}>Start labeling</Link>
        </p>
      )}
      {error && <p className="error">{error}</p>}
    </>
  );
}
