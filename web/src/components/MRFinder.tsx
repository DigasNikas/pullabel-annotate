import { useEffect, useMemo, useState } from "react";
import { api, type ItemRef } from "../api";
import { listMergedMRs, type MergedMR } from "../gitlab";
import { sampleAll, sampleRandom } from "../sampling";

// The server takes up to 10,000 MRs per request; one request makes one
// history entry, so most imports show as a single line.
const CHUNK = 10000;

export type FinderProject = { id: number; label: string };

// MRSelection is what the finder picked: references only (project ID, IID,
// merge SHA), never titles, and how they were found, for the history.
export type MRSelection = { refs: ItemRef[]; search: Record<string, unknown> };

// addMRs sends a selection to a dataset in requests of up to CHUNK MRs.
export async function addMRs(datasetId: string, sel: MRSelection): Promise<{ added: number; skipped: number }> {
  let added = 0;
  let skipped = 0;
  const parts = Math.ceil(sel.refs.length / CHUNK);
  for (let i = 0; i < sel.refs.length; i += CHUNK) {
    const part = parts > 1 ? { part: i / CHUNK + 1, parts } : {};
    const r = await api.send<{ added: number; skipped: number }>("POST", `/api/datasets/${datasetId}/items`, {
      items: sel.refs.slice(i, i + CHUNK),
      search: { ...sel.search, ...part },
    });
    added += r.added;
    skipped += r.skipped;
  }
  return { added, skipped };
}

type Found = { mrs: MergedMR[]; noSha: number; search: Record<string, unknown> };

// MRFinder finds merged MRs in the given projects, in the browser, and lets
// the user take all of them or a random sample. It reports the current
// selection (or null) to its parent, which decides what to do with it.
export function MRFinder({ projects, onSelection }: { projects: FinderProject[]; onSelection: (s: MRSelection | null) => void }) {
  const [off, setOff] = useState<Set<number>>(new Set()); // projects left out of the search
  const [mergedAfter, setMergedAfter] = useState("");
  const [mergedBefore, setMergedBefore] = useState("");
  const [targetBranch, setTargetBranch] = useState("");
  const [found, setFound] = useState<Found | null>(null);
  const [sampling, setSampling] = useState<"all" | "random">("all");
  const [howMany, setHowMany] = useState("100");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const projectKey = projects.map((p) => p.id).join(",");
  const selected = projects.filter((p) => !off.has(p.id));

  // A result found for other projects no longer applies.
  useEffect(() => setFound(null), [projectKey]);

  async function find() {
    setBusy(true);
    setError(null);
    try {
      const filter = { mergedAfter: mergedAfter || undefined, mergedBefore: mergedBefore || undefined, targetBranch: targetBranch || undefined };
      const lists = await Promise.all(selected.map((p) => listMergedMRs(p.id, filter)));
      const all = lists.flat();
      // Some imported or very old MRs have no commit SHA; they can't be labeled.
      const usable = all.filter((m) => m.merge_sha);
      setFound({
        mrs: usable,
        noSha: all.length - usable.length,
        search: {
          project_ids: selected.map((p) => p.id),
          ...(filter.mergedAfter && { merged_after: filter.mergedAfter }),
          ...(filter.mergedBefore && { merged_before: filter.mergedBefore }),
          ...(filter.targetBranch && { target_branch: filter.targetBranch }),
        },
      });
    } catch (e) {
      setFound(null);
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }

  const count = found ? (sampling === "all" ? found.mrs.length : Math.min(Number(howMany) || 0, found.mrs.length)) : 0;

  const selection = useMemo((): MRSelection | null => {
    if (!found || count === 0) return null;
    const picked = sampling === "all" ? sampleAll(found.mrs) : sampleRandom(found.mrs, count);
    return {
      refs: picked.map((m) => ({ project_id: m.project_id, mr_iid: m.iid, merge_sha: m.merge_sha, sampled_by: sampling })),
      search: {
        ...found.search,
        sampling,
        ...(sampling === "random" && { requested: count }),
        found: found.mrs.length,
        without_sha: found.noSha,
      },
    };
  }, [found, sampling, count]);

  useEffect(() => onSelection(selection), [selection, onSelection]);

  if (projects.length === 0) return <p className="muted">Pick a project first; MRs are taken from the dataset's projects.</p>;

  return (
    <div
      className="mr-finder"
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT") {
          e.preventDefault();
          if (!busy && selected.length > 0) find();
        }
      }}
    >
      {projects.length > 1 && (
        <fieldset>
          <legend>Search in</legend>
          {projects.map((p) => (
            <label key={p.id}>
              <input
                type="checkbox"
                checked={!off.has(p.id)}
                onChange={() =>
                  setOff((s) => {
                    const n = new Set(s);
                    if (n.has(p.id)) n.delete(p.id);
                    else n.add(p.id);
                    return n;
                  })
                }
              />{" "}
              {p.label}
            </label>
          ))}
        </fieldset>
      )}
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
        <button type="button" onClick={find} disabled={busy || selected.length === 0}>
          {busy ? "Searching GitLab…" : "Find merged MRs"}
        </button>
      </p>
      {error && <p className="error">{error}</p>}
      {found && (
        <div className="card">
          {found.mrs.length === 0 ? (
            <p>
              No merged MRs found. Check the dates and the target branch, or that you can see the projects' MRs on GitLab (Reporter
              role or higher).
            </p>
          ) : (
            <p>{found.mrs.length} merged MRs found.</p>
          )}
          {found.noSha > 0 && (
            <p className="muted">
              {found.noSha === 1 ? "1 MR has" : `${found.noSha} MRs have`} no commit SHA on GitLab and {found.noSha === 1 ? "was" : "were"}{" "}
              left out.
            </p>
          )}
          {found.mrs.length > 0 && (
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
          )}
        </div>
      )}
    </div>
  );
}
