import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api, ApiError, type Dataset, type ItemRef } from "../api";
import { getMR, GitLabError, GitLabUnauthorized, type MergedMR } from "../gitlab";
import { shortcutFor } from "../keys";
import { useSession } from "../session";

type View =
  | { state: "loading" }
  | { state: "ready"; mr: MergedMR }
  | { state: "noaccess" }
  | { state: "error"; message: string };

const refKey = (r: ItemRef) => `${r.project_id}/${r.mr_iid}`;

// Label shows one MR at a time. MR details come from GitLab in the browser;
// only the chosen key goes to the server. Other raters' labels are never shown.
export default function Label() {
  const { id } = useParams();
  const { user } = useSession();
  const [dataset, setDataset] = useState<Dataset | null>(null);
  const [queue, setQueue] = useState<ItemRef[] | null>(null);
  const [view, setView] = useState<View>({ state: "loading" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const busy = useRef(false);
  // Own MRs hidden in this visit (exclude_authors). Nothing is recorded on the
  // server, so turning exclude_authors off brings them back.
  const hidden = useRef(new Set<string>());
  const [hiddenCount, setHiddenCount] = useState(0);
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
    const q = new URLSearchParams({ limit: "20" });
    if (hidden.current.size > 0) q.set("exclude", [...hidden.current].slice(0, 200).join(","));
    const { items } = await api.get<{ items: ItemRef[] }>(`/api/datasets/${id}/queue?${q}`);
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
    async (op: () => Promise<unknown>) => {
      if (busy.current) return;
      busy.current = true;
      setError(null);
      setNotice(null);
      try {
        await op();
      } catch (e) {
        if (!(e instanceof ApiError && e.status === 409)) {
          setError(String(e));
          busy.current = false;
          return;
        }
        // 409: other raters filled this MR first, or the key was retired. Say so,
        // reload the keys, and move on.
        setNotice("That label wasn't saved: the MR already had enough labels, or the key was retired.");
        api.get<Dataset>(`/api/datasets/${id}`).then(setDataset, () => {});
      }
      try {
        await next();
      } catch (e) {
        setError(String(e));
      } finally {
        busy.current = false;
      }
    },
    [next, id],
  );

  const current = queue?.[0];
  const itemPath = current ? `/api/datasets/${id}/items/${current.project_id}/${current.mr_iid}` : "";
  const skip = useCallback(() => {
    if (itemPath) act(() => api.send("POST", `${itemPath}/skip`));
  }, [act, itemPath]);
  const label = useCallback(
    (key: string) => {
      if (!itemPath) return;
      act(async () => {
        await api.send("PUT", `${itemPath}/label`, { key });
        setDataset((d) => d && { ...d, progress: { ...d.progress, mine: d.progress.mine + 1 } });
      });
    },
    [act, itemPath],
  );
  // hideOwn moves past the rater's own MR without telling the server.
  const hideOwn = useCallback(
    (r: ItemRef) => {
      const k = `${r.project_id}:${r.mr_iid}`;
      // Seen again means the exclude list overflowed: fall back to a skip.
      if (hidden.current.has(k)) return skip();
      hidden.current.add(k);
      setHiddenCount(hidden.current.size);
      act(async () => {});
    },
    [act, skip],
  );

  useEffect(() => {
    if (!current || !dataset) return;
    let cancelled = false;
    setView({ state: "loading" });
    fetchMR(current).then(
      (mr) => {
        if (cancelled) return;
        if (dataset.exclude_authors && mr.author.id === user.id) hideOwn(current);
        else setView({ state: "ready", mr });
      },
      (e) => {
        if (cancelled || e instanceof GitLabUnauthorized) return;
        if (e instanceof GitLabError && (e.status === 403 || e.status === 404)) setView({ state: "noaccess" });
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

  const activeKeys = dataset?.keys.filter((k) => !k.retired) ?? [];

  // Keyboard: 1-9 label, s skip, o open on GitLab.
  const handlers = useRef({ label, skip, view, activeKeys });
  handlers.current = { label, skip, view, activeKeys };
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.metaKey || e.ctrlKey || e.altKey || (e.target as HTMLElement)?.closest?.("input, textarea, select")) return;
      const h = handlers.current;
      if (e.key === "s") h.skip();
      else if (e.key === "o" && h.view.state === "ready") window.open(h.view.mr.web_url, "_blank", "noopener");
      else if (h.view.state === "ready" && /^[1-9]$/.test(e.key)) {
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
        <h1>{dataset.name}</h1>
        <p>Nothing left to label.</p>
        {hiddenCount > 0 && (
          <p className="muted">
            {hiddenCount === 1 ? "1 MR you wrote was" : `${hiddenCount} MRs you wrote were`} hidden, because this dataset
            doesn't let authors label their own MRs.
          </p>
        )}
        <p className="muted">
          You labeled {dataset.progress.mine}. {dataset.progress.complete} of {dataset.progress.items} MRs have all their labels.
        </p>
        <Link to="/">Back to datasets</Link>
      </>
    );

  return (
    <>
      <p className="muted">
        {dataset.name} · you've labeled {dataset.progress.mine}
      </p>
      <section className="card">
        {view.state === "loading" && <p className="muted">Loading MR from GitLab…</p>}
        {view.state === "error" && <p className="error">{view.message}</p>}
        {view.state === "noaccess" && <p>You don't have access to this MR on GitLab.</p>}
        {view.state === "ready" && (
          <>
            <h2>{view.mr.title}</h2>
            <p className="muted">
              !{view.mr.iid} by {view.mr.author.username} · merged {new Date(view.mr.merged_at).toLocaleDateString()}
              {view.mr.changes_count &&
                ` · ${view.mr.changes_count} ${view.mr.changes_count === "1" ? "file" : "files"} changed`}
            </p>
            <p>
              <a href={view.mr.web_url} target="_blank" rel="noopener noreferrer">
                <kbd>o</kbd>Open in GitLab
              </a>
            </p>
          </>
        )}
      </section>
      {view.state === "ready" && (
        <div className="row keys">
          {activeKeys.map((k, i) => (
            <button key={k.key} onClick={() => label(k.key)}>
              {shortcutFor(i) && <kbd>{shortcutFor(i)}</kbd>}
              {k.key}
            </button>
          ))}
        </div>
      )}
      <p>
        <button onClick={skip}>
          {view.state === "ready" && <kbd>s</kbd>}Skip
        </button>
      </p>
      {notice && <p className="muted">{notice}</p>}
      {error && <p className="error">{error}</p>}
    </>
  );
}
