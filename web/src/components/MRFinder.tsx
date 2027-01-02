import { useEffect, useMemo, useRef, useState } from "react";
import { useTerms } from "../terms";
import { api, type ItemRef } from "../api";
import { dateText, dayAfter } from "../dates";
import { getMR, getProject, listMergedMRs, type MergedMR } from "../forge";
import { forgeLookups } from "../limit";
import { applyFilters, filtersSummary, needsDetails, noFilters, type MRFilters } from "../mrFilters";
import { sampleAll, sampleRandom } from "../sampling";
import { FinderFilters } from "./FinderFilters";
import { Title } from "./Title";

// The server takes up to 10,000 MRs per request; one request makes one
// history entry, so most imports show as a single line.
const CHUNK = 10000;

export type FinderProject = { id: number; label: string };

// MRSelection is what the finder picked: references only (project ID, IID and
// commits), never titles, and how they were found, for the history.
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

type Found = { mrs: MergedMR[]; noSha: number; projects: FinderProject[]; search: Record<string, unknown> };

// How far a search is: entries read, and of how many where the forge says.
type Progress = { read: number; total: number | null };

// MRFinder finds merged MRs in the given projects, in the browser, and lets
// the user take all of them, a random sample, or pick them by hand. It reports the current
// selection (or null) to its parent, which decides what to do with it.
export function MRFinder({ projects, onSelection }: { projects: FinderProject[]; onSelection: (s: MRSelection | null) => void }) {
  const t = useTerms();
  const [off, setOff] = useState<Set<number>>(new Set()); // projects left out of the search
  const [from, setFrom] = useState(""); // the first and last day to search
  const [until, setUntil] = useState("");
  const [targetBranch, setTargetBranch] = useState("");
  const [branchTouched, setBranchTouched] = useState(false);
  // The default branch the projects share, and their names, for the hint.
  const [defaultBranch, setDefaultBranch] = useState<{ branch: string; projects: string[] } | null>(null);
  const [found, setFound] = useState<Found | null>(null);
  const [sampling, setSampling] = useState<Sampling>("all");
  const [howMany, setHowMany] = useState("100");
  // Hand-picked MRs, by mrKey. They stay picked through other searches and
  // filters; only those in the list on screen are part of the selection.
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState<Progress | null>(null);
  const search = useRef<AbortController | null>(null); // the latest one
  const [error, setError] = useState<string | null>(null);
  const [filters, setFilters] = useState<MRFilters>(noFilters);
  // Counts read MR by MR, for filters the search couldn't answer.
  const [reading, setReading] = useState<{ done: number; total: number } | null>(null);
  const asked = useRef(new Set<string>());
  // Results from an earlier search, or after the finder is gone, are dropped.
  const generation = useRef(0);
  useEffect(() => () => void generation.current++, []);

  const projectKey = projects.map((p) => p.id).join(",");
  const selected = projects.filter((p) => !off.has(p.id));

  // What was found for other projects no longer applies, nor does a search
  // that still runs. Leaving the page stops it too.
  useEffect(() => {
    setFound(null);
    return () => search.current?.abort();
  }, [projectKey]);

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
    const ctrl = new AbortController();
    search.current = ctrl;
    setBusy(true);
    setError(null);
    setFound(null);
    setProgress(null);
    try {
      const filter = {
        mergedAfter: from || undefined,
        // The client wants the first day to leave out.
        mergedBefore: until ? dayAfter(until) : undefined,
        targetBranch: targetBranch || undefined,
      };
      const parts: Progress[] = selected.map(() => ({ read: 0, total: null }));
      const lists = await Promise.all(
        selected.map((p, i) =>
          listMergedMRs(p.id, filter, {
            signal: ctrl.signal,
            onProgress: (read, total) => {
              parts[i] = { read, total };
              setProgress(
                parts.reduce((a, b) => ({ read: a.read + b.read, total: a.total === null || b.total === null ? null : a.total + b.total })),
              );
            },
          }),
        ),
      );
      const all = lists.flat();
      // Some imported or very old MRs have no commit SHA; they can't be labeled.
      const usable = all.filter((m) => m.merge_sha && m.head_sha);
      asked.current = new Set();
      generation.current++;
      setReading(null);
      setHowMany(String(Math.min(100, Math.max(1, Math.ceil(usable.length / 2)))));
      setFound({
        mrs: usable,
        noSha: all.length - usable.length,
        projects: selected,
        search: {
          project_ids: selected.map((p) => p.id),
          ...(filter.mergedAfter && { merged_after: filter.mergedAfter }),
          ...(filter.mergedBefore && { merged_before: filter.mergedBefore }),
          ...(filter.targetBranch && { target_branch: filter.targetBranch }),
        },
      });
    } catch (e) {
      if (!ctrl.signal.aborted) setError(String(e));
      ctrl.abort(); // the other projects needn't read on
    } finally {
      setBusy(false);
    }
  }

  // A filter the search couldn't answer (comments on GitHub, sizes on
  // GitLab and GitHub) reads each MR it needs, once, a few at a time.
  const missing = useMemo(
    () => (found ? needsDetails(found.mrs, filters).filter((m) => !asked.current.has(mrKey(m))) : []),
    [found, filters],
  );
  useEffect(() => {
    if (missing.length === 0) return;
    for (const m of missing) asked.current.add(mrKey(m));
    const gen = generation.current;
    setReading((r) => ({ done: r?.done ?? 0, total: (r?.total ?? 0) + missing.length }));
    for (const m of missing)
      forgeLookups(() => getMR(m.project_id, m.iid))
        .then(
          (d) => {
            if (gen !== generation.current) return;
            setFound(
              (f) =>
                f && {
                  ...f,
                  mrs: f.mrs.map((x) =>
                    mrKey(x) === mrKey(m)
                      ? { ...x, comments: d.comments ?? x.comments, changes_count: d.changes_count ?? x.changes_count }
                      : x,
                  ),
                },
            );
          },
          () => {},
        )
        .finally(() => {
          if (gen !== generation.current) return;
          setReading((r) => (r && r.done + 1 >= r.total ? null : r && { ...r, done: r.done + 1 }));
        });
  }, [missing]);

  // Until the effect above has asked for them, there's all of them to read.
  const waiting = reading ?? (missing.some((m) => !asked.current.has(mrKey(m))) ? { done: 0, total: missing.length } : null);
  const counted = waiting === null;

  const filtered = useMemo(() => (found ? applyFilters(found.mrs, filters) : { kept: [], unknown: 0 }), [found, filters]);
  const pool = filtered.kept;

  const count = !found
    ? 0
    : sampling === "all"
      ? pool.length
      : sampling === "manual"
        ? pool.filter((m) => picked.has(mrKey(m))).length
        : Math.min(Number(howMany) || 0, pool.length);
  const elsewhere = picked.size - count; // picked by hand, but not in this list

  const selection = useMemo((): MRSelection | null => {
    if (!found || count === 0 || !counted) return null;
    const chosen =
      sampling === "all" ? sampleAll(pool) : sampling === "manual" ? pool.filter((m) => picked.has(mrKey(m))) : sampleRandom(pool, count);
    const narrowed = filtersSummary(filters, pool.length);
    return {
      refs: chosen.map((m) => ({
        project_id: m.project_id,
        mr_iid: m.iid,
        merge_sha: m.merge_sha,
        head_sha: m.head_sha,
        ...(m.base_sha && { base_sha: m.base_sha }),
        sampled_by: sampling,
      })),
      search: {
        ...found.search,
        sampling,
        ...(sampling === "random" && { requested: count }),
        found: found.mrs.length,
        without_sha: found.noSha,
        ...(narrowed && { filters: narrowed }),
      },
    };
  }, [found, sampling, count, picked, pool, filters, counted]);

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
        <fieldset disabled={busy}>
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
          <label htmlFor="from">Merged from</label>
          <input id="from" type="date" max="9999-12-31" value={from} onChange={(e) => setFrom(e.target.value)} disabled={busy} />
        </div>
        <div>
          <label htmlFor="until">Merged until</label>
          <input id="until" type="date" max="9999-12-31" value={until} onChange={(e) => setUntil(e.target.value)} disabled={busy} />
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
            disabled={busy}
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
      <p className="row">
        <button type="button" onClick={find} disabled={busy || selected.length === 0}>
          {busy ? `Searching ${t.name}…` : `Find merged ${t.short}`}
        </button>
        {busy && (
          <button type="button" onClick={() => search.current?.abort()}>
            Stop
          </button>
        )}
        {busy && progress && (
          <span className="muted small">
            {progress.total === null
              ? `Read ${progress.read.toLocaleString()} ${t.long} so far…`
              : `Read ${progress.read.toLocaleString()} of ${progress.total.toLocaleString()} ${t.long}…`}
          </span>
        )}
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
              {found.mrs.length} merged {found.mrs.length === 1 ? t.one : t.short} found.
            </p>
          )}
          {found.noSha > 0 && (
            <p className="muted">
              {found.noSha === 1 ? `1 ${t.one} has` : `${found.noSha} ${t.short} have`} no commit SHA on {t.name} and{" "}
              {found.noSha === 1 ? "was" : "were"} left out.
            </p>
          )}
          {found.mrs.length > 0 && (
            <FinderFilters
              mrs={found.mrs}
              filters={filters}
              onChange={setFilters}
              matched={pool.length}
              unknown={filtered.unknown}
              reading={waiting}
            />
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
                    max={pool.length}
                    value={howMany}
                    onChange={(e) => setHowMany(e.target.value)}
                  />
                </div>
              )}
            </div>
          )}
          {sampling === "random" && found.mrs.length > 0 && (
            <p className="muted small">
              {count} of {pool.length}, picked at random.
            </p>
          )}
          {sampling === "manual" && found.mrs.length > 0 && (
            <div className="hand-pick">
              <p className="row muted small">
                {count} of {pool.length} picked.
                <button type="button" className="link" onClick={() => setPicked((s) => new Set([...s, ...pool.map(mrKey)]))}>
                  Pick all
                </button>
                <button type="button" className="link" onClick={() => setPicked(new Set())}>
                  Clear
                </button>
              </p>
              {elsewhere > 0 && (
                <p className="muted small">
                  {elsewhere} picked earlier {elsewhere === 1 ? "isn't" : "aren't"} in this list and won't be added.
                </p>
              )}
              <ul>
                {pool.map((m) => {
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
                          {found.projects.length > 1 && found.projects.find((p) => p.id === m.project_id)?.label}
                          {t.ref}
                          {m.iid}
                        </span>{" "}
                        <Title text={m.title} />
                      </label>
                      <span className="muted small">
                        {m.author.username}, {dateText(m.merged_at)}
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
