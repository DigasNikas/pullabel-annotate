import { useEffect, useMemo, useState } from "react";
import { useTerms } from "../terms";
import { api, type ItemRef } from "../api";
import { getProject, listMergedMRs, type MergedMR } from "../forge";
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
// the user take all of them, a random sample, or pick them by hand. It reports the current
// selection (or null) to its parent, which decides what to do with it.
export function MRFinder({ projects, onSelection }: { projects: FinderProject[]; onSelection: (s: MRSelection | null) => void }) {
  const t = useTerms();
  const [off, setOff] = useState<Set<number>>(new Set()); // projects left out of the search
  const [mergedAfter, setMergedAfter] = useState("");
  const [mergedBefore, setMergedBefore] = useState("");
  const [targetBranch, setTargetBranch] = useState("");
  const [branchTouched, setBranchTouched] = useState(false);
  // The default branch the projects share, and their names, for the hint.
  const [defaultBranch, setDefaultBranch] = useState<{ branch: string; projects: string[] } | null>(null);
  const [found, setFound] = useState<Found | null>(null);
  const [sampling, setSampling] = useState<Sampling>("all");
  const [howMany, setHowMany] = useState("100");
  const [picked, setPicked] = useState<Set<string>>(new Set()); // hand-picked MRs, by mrKey
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const projectKey = projects.map((p) => p.id).join(",");
  const selected = projects.filter((p) => !off.has(p.id));

  // A result found for other projects no longer applies.
  useEffect(() => setFound(null), [projectKey]);

  // Start the target branch at the projects' default branch, when they share
  // one and the user hasn't typed their own.
  useEffect(() => {
    if (!projectKey) return;
    let cancelled = false;
    Promise.all(
      projectKey.split(",").map((id) =>
        getProject(Number(id)).then(
          (p) => ({ name: p.path_with_namespace, branch: p.default_branch ?? "" }),
          () => ({ name: "", branch: "" }),
        ),
      ),
    )
      .then((ps) => {
        if (cancelled) return;
        const shared = ps.every((p) => p.branch && p.branch === ps[0].branch) ? ps[0].branch : "";
        setDefaultBranch(shared ? { branch: shared, projects: ps.map((p) => p.name) } : null);
        if (!branchTouched) setTargetBranch(shared);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [projectKey, branchTouched]);

  async function find() {
    setBusy(true);
    setError(null);
    try {
      const filter = {
        mergedAfter: mergedAfter || undefined,
        mergedBefore: mergedBefore || undefined,
        targetBranch: targetBranch || undefined,
      };
      const lists = await Promise.all(selected.map((p) => listMergedMRs(p.id, filter)));
      const all = lists.flat();
      // Some imported or very old MRs have no commit SHA; they can't be labeled.
      const usable = all.filter((m) => m.merge_sha);
      setPicked(new Set());
      setHowMany(String(Math.min(100, Math.max(1, Math.ceil(usable.length / 2)))));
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

  const count = !found
    ? 0
    : sampling === "all"
      ? found.mrs.length
      : sampling === "manual"
        ? picked.size
        : Math.min(Number(howMany) || 0, found.mrs.length);

  const selection = useMemo((): MRSelection | null => {
    if (!found || count === 0) return null;
    const chosen =
      sampling === "all"
        ? sampleAll(found.mrs)
        : sampling === "manual"
          ? found.mrs.filter((m) => picked.has(mrKey(m)))
          : sampleRandom(found.mrs, count);
    return {
      refs: chosen.map((m) => ({
        project_id: m.project_id,
        mr_iid: m.iid,
        merge_sha: m.merge_sha,
        ...(m.head_sha && { head_sha: m.head_sha }),
        ...(m.base_sha && { base_sha: m.base_sha }),
        sampled_by: sampling,
      })),
      search: {
        ...found.search,
        sampling,
        ...(sampling === "random" && { requested: count }),
        found: found.mrs.length,
        without_sha: found.noSha,
      },
    };
  }, [found, sampling, count, picked]);

  useEffect(() => onSelection(selection), [selection, onSelection]);

  if (projects.length === 0)
    return (
      <p className="muted">
        Pick a {t.project} first; {t.short} are taken from the dataset's {t.projects}.
      </p>
    );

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
      <h3 className="step">
        <span aria-hidden="true">1</span> Search
      </h3>
      <div className="row finder-filters">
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
          <input
            id="branch"
            value={targetBranch}
            onChange={(e) => {
              setBranchTouched(true);
              setTargetBranch(e.target.value);
            }}
            placeholder="any branch"
            aria-describedby="branch-hint"
          />
        </div>
      </div>
      <p id="branch-hint" className="muted small branch-hint">
        {!targetBranch.trim()
          ? "Searching every branch."
          : defaultBranch && targetBranch.trim() === defaultBranch.branch
            ? `${defaultBranch.branch} is the default branch of ${listNames(defaultBranch.projects)}. Clear it to search every branch.`
            : `Only ${t.short} merged into ${targetBranch.trim()}.`}
      </p>
      <p>
        <button type="button" onClick={find} disabled={busy || selected.length === 0}>
          {busy ? `Searching ${t.name}…` : `Find merged ${t.short}`}
        </button>
      </p>
      {error && <p className="error">{error}</p>}
      {found && (
        <div className="finder-results">
          <h3 className="step">
            <span aria-hidden="true">2</span> Choose
          </h3>
          {found.mrs.length === 0 ? (
            <p>
              No merged {t.short} found. Check the dates and the target branch, or that you can see the {t.projects}' {t.long} on {t.name}
              {t.name === "GitLab" ? " (Reporter role or higher)" : ""}.
            </p>
          ) : (
            <p>
              {found.mrs.length} merged {t.short} found.
            </p>
          )}
          {found.noSha > 0 && (
            <p className="muted">
              {found.noSha === 1 ? `1 ${t.one} has` : `${found.noSha} ${t.short} have`} no commit SHA on {t.name} and{" "}
              {found.noSha === 1 ? "was" : "were"} left out.
            </p>
          )}
          {found.mrs.length > 0 && (
            <div className="row">
              <div>
                <label htmlFor="sampling">Sampling</label>
                <select id="sampling" value={sampling} onChange={(e) => setSampling(e.target.value as Sampling)}>
                  <option value="all">All of them</option>
                  <option value="random">Random sample</option>
                  <option value="manual">Pick by hand</option>
                </select>
              </div>
              {sampling === "random" && (
                <div>
                  <label htmlFor="howmany">How many</label>
                  <input
                    id="howmany"
                    type="number"
                    min={1}
                    max={found.mrs.length}
                    value={howMany}
                    onChange={(e) => setHowMany(e.target.value)}
                  />
                </div>
              )}
            </div>
          )}
          {sampling === "random" && found.mrs.length > 0 && (
            <p className="muted small">
              {count} of {found.mrs.length}, picked at random.
            </p>
          )}
          {sampling === "manual" && found.mrs.length > 0 && (
            <div className="hand-pick">
              <p className="row muted small">
                {picked.size} of {found.mrs.length} picked.
                <button type="button" className="link" onClick={() => setPicked(new Set(found.mrs.map(mrKey)))}>
                  Pick all
                </button>
                <button type="button" className="link" onClick={() => setPicked(new Set())}>
                  Clear
                </button>
              </p>
              <ul>
                {found.mrs.map((m) => {
                  const k = mrKey(m);
                  return (
                    <li key={k}>
                      <label>
                        <input
                          type="checkbox"
                          checked={picked.has(k)}
                          onChange={() =>
                            setPicked((s) => {
                              const n = new Set(s);
                              if (n.has(k)) n.delete(k);
                              else n.add(k);
                              return n;
                            })
                          }
                        />{" "}
                        <span className="muted">
                          {t.ref}
                          {m.iid}
                        </span>{" "}
                        {m.title}
                      </label>
                      <span className="muted small">
                        {m.author.username}, {new Date(m.merged_at).toLocaleDateString()}
                        {m.web_url && (
                          <>
                            {" "}
                            <a href={m.web_url} target="_blank" rel="noopener noreferrer">
                              open
                            </a>
                          </>
                        )}
                      </span>
                    </li>
                  );
                })}
              </ul>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

type Sampling = "all" | "random" | "manual";

const mrKey = (m: MergedMR) => `${m.project_id}:${m.iid}`;

function listNames(names: string[]) {
  const n = names.filter(Boolean);
  if (n.length === 0) return "these projects";
  if (n.length === 1) return n[0];
  return `${n.slice(0, -1).join(", ")} and ${n[n.length - 1]}`;
}
