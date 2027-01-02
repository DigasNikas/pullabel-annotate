import { Fragment, lazy, type CSSProperties, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { useTerms } from "../terms";
import { Link, useParams } from "react-router-dom";
import { BackLink } from "../components/BackLink";
import { LabelDone } from "../components/LabelDone";
import { Title } from "../components/Title";
import { api, ApiError, type Dataset, type ItemRef, type Part } from "../api";
import { dateText } from "../dates";
import { commitURL, getMR, ForgeError, ForgeUnauthorized, projectName, type MergedMR } from "../forge";
import { isShortcut, shortcutFor } from "../keys";
import { revisionDrift } from "../revision";

type View = { state: "loading" } | { state: "ready"; mr: MergedMR } | { state: "noaccess" } | { state: "error"; message: string };

const refKey = (r: ItemRef) => `${r.project_id}/${r.mr_iid}`;

const SKIP = "\u0000skip"; // can't clash with a label key

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

// pauses says how long the chosen label stays on screen before the card
// leaves, and how long leaving takes. Shorter when the user asks for less motion.
function pauses() {
  const reduce = typeof window.matchMedia !== "function" || window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  return reduce ? { hold: 120, out: 0 } : { hold: 380, out: 170 };
}

// titleHeight tells the styles how high the MR's title is: it stays on screen,
// so what's under it has to stop below it.
function titleHeight(title: HTMLElement | null) {
  if (!title) return;
  const o = new ResizeObserver(() => title.parentElement?.style.setProperty("--mr-head", `${title.offsetHeight}px`));
  o.observe(title);
  return () => o.disconnect();
}

// The MR viewer (Markdown, diffs, syntax colouring) loads on the labeling page
// only, so the rest of the app stays small.
const MRView = lazy(() => import("../components/MRView").then((m) => ({ default: m.MRView })));

// Label shows one MR at a time. MR details come from GitLab in the browser;
// only the chosen key goes to the server. Other raters' labels are never shown.
export default function Label() {
  const { id } = useParams();
  const t = useTerms();
  const [dataset, setDataset] = useState<Dataset | null>(null);
  const [queue, setQueue] = useState<ItemRef[] | null>(null);
  const [view, setView] = useState<View>({ state: "loading" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const busy = useRef(false);
  // Feedback while an answer is saved: the chosen tape (or SKIP), then the
  // card leaving, then a line saying what was saved.
  const [chosen, setChosen] = useState<string | null>(null);
  const [leaving, setLeaving] = useState(false);
  const [saved, setSaved] = useState<string | null>(null);
  // Leaving the page during the pause must not go on to fetch the next MR.
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);
  // The last answer given on this page, so it can be taken back with Undo.
  const [last, setLast] = useState<{ ref: ItemRef; kind: "label" | "skip" } | null>(null);
  const mrCache = useRef(new Map<string, Promise<MergedMR>>());

  const fetchMR = useCallback((r: ItemRef) => {
    let p = mrCache.current.get(refKey(r));
    if (!p) {
      p = getMR(r.project_id, r.mr_iid);
      p.catch(() => mrCache.current.delete(refKey(r)));
      mrCache.current.set(refKey(r), p);
    }
    return p;
  }, []);

  const fetchQueue = useCallback(async () => {
    const { items } = await api.get<{ items: ItemRef[] }>(`/api/datasets/${id}/queue?limit=20`);
    return items;
  }, [id]);

  useEffect(() => {
    Promise.all([api.get<Dataset>(`/api/datasets/${id}`), fetchQueue()])
      .then(([d, items]) => {
        setDataset(d);
        setQueue(items);
      })
      .catch((e) => setError(String(e)));
  }, [id, fetchQueue]);

  // next drops the current item and refills from the server when the batch runs out.
  const next = useCallback(async () => {
    const rest = (queue ?? []).slice(1);
    if (rest.length > 0) {
      setQueue(rest);
      return;
    }
    const items = await fetchQueue();
    setQueue(items);
    if (items.length === 0) setDataset(await api.get<Dataset>(`/api/datasets/${id}`));
  }, [queue, fetchQueue, id]);

  // act runs one label or skip, then moves to the next item. Further key
  // presses are ignored until the next item is on screen, so a quick second
  // press can't relabel the item just answered.
  const act = useCallback(
    async (op: () => Promise<unknown>, choice: string, done: string) => {
      if (busy.current) return;
      busy.current = true;
      setError(null);
      setNotice(null);
      setChosen(choice);
      const { hold, out } = pauses();
      try {
        // Keep the choice on screen for a moment even when the server is quick.
        await Promise.all([op(), wait(hold)]);
        if (!alive.current) return;
        setSaved(done);
      } catch (e) {
        if (!(e instanceof ApiError && e.status === 409)) {
          setError(String(e));
          setChosen(null);
          busy.current = false;
          return;
        }
        // 409: the key was retired meanwhile. Say so, reload the keys, move on.
        setNotice("That label wasn't saved: the key was retired. The keys have been reloaded.");
        api.get<Dataset>(`/api/datasets/${id}`).then(setDataset, () => {});
      }
      if (!alive.current) return;
      setLeaving(true);
      await wait(out);
      if (!alive.current) return;
      try {
        await next();
      } catch (e) {
        setError(String(e));
      } finally {
        setChosen(null);
        setLeaving(false);
        busy.current = false;
      }
    },
    [next, id],
  );

  const current = queue?.[0];
  const itemPath = current ? `/api/datasets/${id}/items/${current.project_id}/${current.mr_iid}` : "";
  const skip = useCallback(() => {
    if (!itemPath || !current) return;
    const ref = current;
    // Tell the server when the rater couldn't open the MR, for the owner's progress view.
    const noAccess = view.state === "noaccess";
    act(
      async () => {
        if (noAccess) await api.send("POST", `${itemPath}/skip`, { reason: "no_access" });
        else await api.send("POST", `${itemPath}/skip`);
        setLast({ ref, kind: "skip" });
      },
      SKIP,
      `${t.ref}${ref.mr_iid} skipped`,
    );
  }, [act, itemPath, current, view.state, t.ref]);
  const label = useCallback(
    (key: string) => {
      if (!itemPath || !current) return;
      const ref = current;
      act(
        async () => {
          await api.send("PUT", `${itemPath}/label`, { key });
          setDataset((d) => d && { ...d, progress: { ...d.progress, mine: d.progress.mine + 1 } });
          setLast({ ref, kind: "label" });
        },
        key,
        `${t.ref}${ref.mr_iid} labeled ${key}`,
      );
    },
    [act, itemPath, current, t.ref],
  );
  // undo takes back the last answer and puts that MR in front again.
  const undo = useCallback(async () => {
    if (!last || busy.current) return;
    busy.current = true;
    setError(null);
    setNotice(null);
    try {
      await api.send("DELETE", `/api/datasets/${id}/items/${last.ref.project_id}/${last.ref.mr_iid}/${last.kind}`);
      if (last.kind === "label") setDataset((d) => d && { ...d, progress: { ...d.progress, mine: d.progress.mine - 1 } });
      setQueue((q) => [last.ref, ...(q ?? []).filter((r) => refKey(r) !== refKey(last.ref))]);
      setSaved(`Took back your answer for ${t.ref}${last.ref.mr_iid}`);
      setLast(null);
    } catch (e) {
      setError(String(e));
    } finally {
      busy.current = false;
    }
  }, [last, id, t.ref]);

  useEffect(() => {
    if (!current || !dataset) return;
    let cancelled = false;
    setView({ state: "loading" });
    fetchMR(current).then(
      (mr) => {
        if (cancelled) return;
        setView({ state: "ready", mr });
      },
      (e) => {
        if (cancelled || e instanceof ForgeUnauthorized) return;
        if (e instanceof ForgeError && (e.status === 403 || e.status === 404)) setView({ state: "noaccess" });
        else setView({ state: "error", message: String(e) });
      },
    );
    if (queue && queue[1]) fetchMR(queue[1]).catch(() => {});
    return () => {
      cancelled = true;
    };
    // Re-run only when the current item changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current && refKey(current), dataset]);

  // Each MR starts at its top, wherever in the last one you labeled.
  const currentKey = current && refKey(current);
  useEffect(() => {
    window.scrollTo(0, 0);
  }, [currentKey]);

  // An MR whose commits changed since it was added can't be labeled: what's
  // on screen may not be what the label would refer to. It can be skipped.
  const drift = current && view.state === "ready" ? revisionDrift(current, view.mr) : null;
  const canLabel = view.state === "ready" && !drift;
  const activeKeys = dataset?.keys.filter((k) => !k.retired) ?? [];
  // The parts of the MR this dataset keeps from raters.
  const hidden = dataset?.hidden ?? [];
  const shows = (p: Part) => !hidden.includes(p);
  // !12 alone doesn't say which, once the dataset has several projects.
  const several = new Set([...(dataset?.source_project_ids ?? []), ...(queue ?? []).map((r) => r.project_id)]).size > 1;
  const number = (mr: MergedMR) => `${several ? projectName(mr.web_url) : ""}${t.ref}${mr.iid}`;

  // Keyboard: 1-9 label, s skip, u undo, o open on GitLab.
  const handlers = useRef({ label, skip, undo, view, activeKeys, canLabel, hidden });
  handlers.current = { label, skip, undo, view, activeKeys, canLabel, hidden };
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (!isShortcut(e)) return;
      const h = handlers.current;
      if (e.key === "s") h.skip();
      else if (e.key === "u") h.undo();
      else if (e.key === "o" && h.view.state === "ready" && !h.hidden.includes("forge_links"))
        window.open(h.view.mr.web_url, "_blank", "noopener");
      else if (h.canLabel && /^[1-9]$/.test(e.key)) {
        const k = h.activeKeys[Number(e.key) - 1];
        if (k) h.label(k.key);
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  if (!dataset || !queue) return error ? <p className="error">{error}</p> : <p className="muted">Loading…</p>;

  if (!current)
    return (
      <>
        <BackLink />
        <h1>{dataset.name}</h1>
        <LabelDone dataset={dataset} onUndo={last ? undo : undefined} />
      </>
    );

  return (
    <>
      <div className="label-head">
        <div>
          <BackLink />
          <h1>{dataset.name}</h1>
        </div>
        <Link to={`/datasets/${id}/mine`}>Your labels</Link>
      </div>
      {/* The MR: its title is the page's heading, and stays at the top (with the link to the forge) while you read. */}
      <section key={refKey(current)} className={`mr${leaving ? " leaving" : ""}`} aria-busy={view.state === "loading"}>
        {view.state === "loading" && (
          <>
            <span className="sr-only">Loading from {t.name}…</span>
            <span className="skeleton w-65 tall" />
            <span className="skeleton w-40" />
            <span className="skeleton w-25" />
          </>
        )}
        {view.state === "error" && <p className="error">{view.message}</p>}
        {view.state === "noaccess" && (
          <p>
            You don't have access to this {t.one} on {t.name}.
          </p>
        )}
        {view.state === "ready" && (
          <>
            <div className="mr-head" ref={titleHeight}>
              <div className="mr-title">
                <h2>{shows("title") ? <Title text={view.mr.title} /> : number(view.mr)}</h2>
                <p className="muted">
                  {[
                    shows("title") && `${number(view.mr)}${shows("author") ? ` by ${view.mr.author.username}` : ""}`,
                    !shows("title") && shows("author") && `By ${view.mr.author.username}`,
                    shows("author") && `merged ${dateText(view.mr.merged_at)}`,
                    view.mr.changes_count && `${view.mr.changes_count} ${view.mr.changes_count === "1" ? "file" : "files"} changed`,
                    current && (
                      <>
                        you're labeling commit{" "}
                        {shows("forge_links") ? (
                          <a href={commitURL(view.mr.web_url, current.merge_sha)} target="_blank" rel="noopener noreferrer">
                            <code>{current.merge_sha.slice(0, 7)}</code>
                          </a>
                        ) : (
                          <code>{current.merge_sha.slice(0, 7)}</code>
                        )}
                      </>
                    ),
                  ]
                    .filter(Boolean)
                    .map((part, i) => (
                      <Fragment key={i}>
                        {i > 0 && " · "}
                        {part}
                      </Fragment>
                    ))}
                </p>
              </div>
              {shows("forge_links") && (
                <a className="button open-mr" href={view.mr.web_url} target="_blank" rel="noopener noreferrer">
                  <kbd>o</kbd>Open in {t.name}
                </a>
              )}
            </div>
            {drift && (
              <p role="alert" className="error">
                {drift.now ? (
                  <>
                    {t.name} now reports {drift.what === "head" ? "head commit" : "commit"} <code>{drift.now.slice(0, 7)}</code> for this{" "}
                    {t.one}, not <code>{drift.stored.slice(0, 7)}</code> as when it was added.
                  </>
                ) : (
                  <>
                    {t.name} no longer reports the {drift.what === "head" ? "head commit" : "commit"}{" "}
                    <code>{drift.stored.slice(0, 7)}</code> this {t.one} was added with.
                  </>
                )}{" "}
                What's shown here may not be what was added, so it can't be labeled. Skip it, and let the dataset's owner know.
              </p>
            )}
            <Suspense fallback={<p className="muted mr-loading">Loading the {t.one} viewer…</p>}>
              {(["description", "changes", "commits", "discussions"] as Part[]).some(shows) && (
                <MRView key={refKey(current!)} mr={view.mr} headSha={current!.head_sha} hidden={hidden} />
              )}
            </Suspense>
          </>
        )}
      </section>
      {/* The labels stay at the bottom of the screen, so you can label from anywhere in a long diff.
          Its top edge fills as you go. */}
      <div
        className="label-bar"
        style={{ "--done": `${Math.min(100, (100 * dataset.progress.mine) / Math.max(1, dataset.progress.items))}%` } as CSSProperties}
      >
        <span
          className="bar-progress"
          role="progressbar"
          aria-label={`Your progress in ${dataset.name}`}
          aria-valuemin={0}
          aria-valuemax={dataset.progress.items}
          aria-valuenow={dataset.progress.mine}
        />
        {notice && (
          <p role="alert" className="bar-note">
            {notice}
          </p>
        )}
        {error && (
          <p role="alert" className="bar-note error">
            {error}
          </p>
        )}
        {canLabel && (
          <div className="row keys">
            {activeKeys.map((k, i) => (
              <button
                key={k.key}
                onClick={() => label(k.key)}
                aria-pressed={chosen === k.key ? true : undefined}
                className={chosen === k.key ? "chosen" : chosen ? "dimmed" : undefined}
              >
                {shortcutFor(i) && <kbd>{shortcutFor(i)}</kbd>}
                {k.key}
              </button>
            ))}
          </div>
        )}
        <div className="bar-actions">
          <div className="bar-status muted">
            {/* What was saved and Undo have a line to themselves, so the count stays put from one answer to the next. */}
            <p className="bar-saved">
              {saved && (
                <span role="status" key={saved} className="saved">
                  <span aria-hidden="true">✓</span> {saved}
                </span>
              )}
              {last && (
                <button type="button" className="link" onClick={undo}>
                  <kbd>u</kbd>Undo
                </button>
              )}
            </p>
            <p>
              you've labeled {dataset.progress.mine} of {dataset.progress.items}
            </p>
          </div>
          <button
            onClick={skip}
            aria-pressed={chosen === SKIP ? true : undefined}
            className={chosen === SKIP ? "chosen-skip" : chosen ? "dimmed" : undefined}
          >
            {view.state === "ready" && <kbd>s</kbd>}Skip
          </button>
        </div>
      </div>
    </>
  );
}
