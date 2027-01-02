import { useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { dateText, timeText } from "../dates";
import { shortNames } from "../diff/names";
import { useTerms } from "../terms";
import {
  getMRCommits,
  getMRDiffs,
  getMRDiscussions,
  type Commit,
  type Discussion,
  type FileDiff,
  type MergedMR,
  type Note,
  projectURL,
} from "../forge";
import { DiffFile, fileStats, fileTitle, startsFolded, type ViewMode } from "./DiffFile";
import { Markdown } from "./Markdown";
import { Title } from "./Title";
import type { Part } from "../api";
import { isShortcut } from "../keys";

type Tab = "description" | "changes" | "commits" | "discussions";
type Loaded<T> = T | "loading" | { error: string };

const VIEW_KEY = "pullabel.diff_view";

// MRView shows an MR inside the app, the way a reviewer reads it: its
// description, its changes (file tree, unified or side by side, coloured,
// with more context on demand), its commits and its comment threads. All of
// it comes from GitLab in the browser, with the rater's own access.
// Keys: d switches between description and changes, n and p move between files.
// headSha is the head commit stored with the item, for reading more context.
// hidden lists the parts the dataset keeps from raters: their tabs are left
// out, and with one left there are no tabs at all.
export function MRView({ mr, headSha, hidden = [] }: { mr: MergedMR; headSha: string; hidden?: Part[] }) {
  const t = useTerms();
  const shown = (["description", "changes", "commits", "discussions"] as Tab[]).filter((x) => !hidden.includes(x));
  const [tab, setTab] = useState<Tab>(shown[0] ?? "description");
  const [diffs, setDiffs] = useState<Loaded<FileDiff[]> | null>(null);
  const [commits, setCommits] = useState<Loaded<Commit[]> | null>(null);
  const [discussions, setDiscussions] = useState<Loaded<Discussion[]> | null>(null);
  const [mode, setMode] = useState<ViewMode>(() => (localStorage.getItem(VIEW_KEY) === "split" ? "split" : "unified"));
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const [viewed, setViewed] = useState<Record<string, boolean>>({});
  const [filter, setFilter] = useState("");
  const [showLate, setShowLate] = useState(false);
  const current = useRef(0);
  const projectBase = projectURL(mr.web_url);

  // Load each tab's data the first time it's opened.
  useEffect(() => {
    const load = <T,>(set: (v: Loaded<T>) => void, f: () => Promise<T>) => {
      set("loading");
      f().then(set, (e) => set({ error: String(e) }));
    };
    if (tab === "changes" && diffs === null)
      load<FileDiff[]>(
        (v) => {
          setDiffs(v);
          if (Array.isArray(v)) setOpen(Object.fromEntries(v.map((f) => [fileTitle(f), !startsFolded(f)])));
        },
        () => getMRDiffs(mr.project_id, mr.iid),
      );
    if (tab === "commits" && commits === null) load(setCommits, () => getMRCommits(mr.project_id, mr.iid));
    if (tab === "discussions" && discussions === null) load(setDiscussions, () => getMRDiscussions(mr.project_id, mr.iid));
  }, [tab, diffs, commits, discussions, mr.project_id, mr.iid]);

  // Comments posted after the merge can say how the change turned out (a
  // revert, an incident), which a rater judging the change shouldn't see
  // unless they ask.
  const mergedAt = new Date(mr.merged_at).getTime();
  const late = (n: Note) => new Date(n.created_at).getTime() > mergedAt;
  const allThreads = Array.isArray(discussions) ? discussions : [];
  const lateCount = allThreads.reduce((c, d) => c + d.notes.filter(late).length, 0);
  const threads = showLate
    ? allThreads
    : allThreads.map((d) => ({ ...d, notes: d.notes.filter((n) => !late(n)) })).filter((d) => d.notes.length > 0);
  const comments = (n: number) => `${n} ${n === 1 ? "comment" : "comments"}`;

  const files = useMemo(() => (Array.isArray(diffs) ? diffs : []), [diffs]);
  const counts = useMemo(() => new Map(files.map((f) => [fileTitle(f), fileStats(f)])), [files]);
  const names = useMemo(() => {
    const short = shortNames(files.map(fileTitle));
    return new Map(files.map((f, i) => [fileTitle(f), short[i]]));
  }, [files]);
  const shownFiles = files.filter((f) => fileTitle(f).toLowerCase().includes(filter.toLowerCase()));

  const goTo = (i: number) => {
    const f = shownFiles[i];
    if (!f) return;
    current.current = i;
    setOpen((o) => ({ ...o, [fileTitle(f)]: true }));
    document.getElementById(`file-${fileTitle(f)}`)?.scrollIntoView({ block: "start" });
  };

  // The changes keep their place while you look at another tab, which starts at
  // its top.
  const strip = useRef<HTMLDivElement>(null);
  const place = useRef<number | null>(null);
  const show = (to: Tab) => {
    if (tab === "changes") place.current = window.scrollY;
    flushSync(() => setTab(to));
    if (to === "changes" && place.current !== null) window.scrollTo(0, place.current);
    else strip.current?.scrollIntoView({ block: "nearest" });
  };

  const both = shown.includes("description") && shown.includes("changes");
  const keys = useRef({ tab, goTo, show, count: shownFiles.length, both });
  keys.current = { tab, goTo, show, count: shownFiles.length, both };
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (!isShortcut(e)) return;
      const k = keys.current;
      if (e.key === "d" && k.both) k.show(k.tab === "changes" ? "description" : "changes");
      else if (k.tab === "changes" && e.key === "n") k.goTo(Math.min(current.current + 1, k.count - 1));
      else if (k.tab === "changes" && e.key === "p") k.goTo(Math.max(current.current - 1, 0));
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const setView = (m: ViewMode) => {
    setMode(m);
    localStorage.setItem(VIEW_KEY, m);
  };
  const viewedCount = files.filter((f) => viewed[fileTitle(f)]).length;
  const tabs = (
    [
      { id: "description", label: "Description" },
      { id: "changes", label: files.length ? `Changes (${files.length})` : "Changes" },
      { id: "commits", label: "Commits" },
      { id: "discussions", label: "Discussions" },
    ] as { id: Tab; label: string }[]
  ).filter((x) => shown.includes(x.id));

  return (
    <div className="mr-view">
      {tabs.length > 1 && (
        <div role="tablist" className="tabs" aria-label={t.one} ref={strip}>
          {tabs.map((it) => (
            <button key={it.id} role="tab" type="button" aria-selected={tab === it.id} onClick={() => show(it.id)}>
              {it.label}
            </button>
          ))}
          {both && (
            <span className="muted tab-hint">
              <kbd>d</kbd>description / changes
            </span>
          )}
        </div>
      )}

      {tab === "description" &&
        (mr.description ? (
          <Markdown text={mr.description} base={projectBase} />
        ) : (
          <p className="muted">This {t.one} has no description.</p>
        ))}

      {tab === "changes" && (
        <State value={diffs} empty={`This ${t.one} has no file changes.`} forge={t.name}>
          <div className="changes">
            <nav className="file-tree" aria-label="Files">
              <input aria-label="Filter files" placeholder="Filter files" value={filter} onChange={(e) => setFilter(e.target.value)} />
              <p className="muted small">
                {viewedCount} of {files.length} viewed
              </p>
              <ul>
                {shownFiles.map((f, i) => {
                  const c = counts.get(fileTitle(f));
                  return (
                    <li key={fileTitle(f)} className={viewed[fileTitle(f)] ? "viewed" : undefined}>
                      <button type="button" className="link" onClick={() => goTo(i)} title={fileTitle(f)}>
                        {names.get(fileTitle(f))}
                      </button>
                      <span className="counts">
                        <span className="plus">+{c?.added ?? 0}</span> <span className="minus">−{c?.removed ?? 0}</span>
                      </span>
                    </li>
                  );
                })}
              </ul>
              {shownFiles.length === 0 && <p className="muted small">No file matches.</p>}
            </nav>
            <div className="file-list">
              <div className="row diff-tools">
                <div className="row" role="group" aria-label="Layout">
                  <button type="button" aria-pressed={mode === "unified"} onClick={() => setView("unified")}>
                    Inline
                  </button>
                  <button type="button" aria-pressed={mode === "split"} onClick={() => setView("split")}>
                    Side by side
                  </button>
                </div>
                <button type="button" onClick={() => setOpen(Object.fromEntries(files.map((f) => [fileTitle(f), true])))}>
                  Expand all
                </button>
                <button type="button" onClick={() => setOpen({})}>
                  Collapse all
                </button>
                <span className="muted small file-hint">
                  <kbd>n</kbd>
                  <kbd>p</kbd>next / previous file
                </span>
              </div>
              {shownFiles.map((f) => {
                const name = fileTitle(f);
                return (
                  <DiffFile
                    key={name}
                    file={f}
                    projectId={mr.project_id}
                    headSha={headSha}
                    mode={mode}
                    open={!!open[name]}
                    viewed={!!viewed[name]}
                    onToggle={() => setOpen((o) => ({ ...o, [name]: !o[name] }))}
                    onViewed={(v) => {
                      setViewed((s) => ({ ...s, [name]: v }));
                      setOpen((o) => ({ ...o, [name]: !v }));
                    }}
                  />
                );
              })}
            </div>
          </div>
        </State>
      )}

      {tab === "commits" && (
        <State value={commits} empty="No commits to show." forge={t.name}>
          <ul className="commits">
            {(Array.isArray(commits) ? commits : []).map((c) => (
              <li key={c.id}>
                <a href={c.web_url} target="_blank" rel="noopener noreferrer">
                  <Title text={c.title} />
                </a>
                <span className="muted">
                  <code>{c.short_id}</code> {c.author_name}, {dateText(c.created_at)}
                </span>
              </li>
            ))}
          </ul>
        </State>
      )}

      {tab === "discussions" && (
        <>
          {lateCount > 0 && (
            <p className="row muted small">
              {showLate
                ? `Showing ${comments(lateCount)} from after the merge.`
                : `Hiding ${comments(lateCount)} from after the merge: they can say how the change turned out.`}
              <button type="button" className="link" onClick={() => setShowLate((v) => !v)}>
                {showLate ? "Hide them" : `Show ${comments(lateCount)} from after the merge`}
              </button>
            </p>
          )}
          <State
            value={Array.isArray(discussions) ? threads : discussions}
            empty={lateCount > 0 ? "Nobody commented before the merge." : `Nobody commented on this ${t.one}.`}
            forge={t.name}
          >
            <div className="discussions">
              {threads.map((d) => {
                const first = d.notes[0];
                const where = first.position?.new_path
                  ? `${first.position.new_path}${first.position.new_line ? `, line ${first.position.new_line}` : ""}`
                  : first.position?.old_path
                    ? `${first.position.old_path}${first.position.old_line ? `, old line ${first.position.old_line}` : ""}`
                    : null;
                return (
                  <article key={d.id} className="thread">
                    <header className="row">
                      {where && <code>{where}</code>}
                      {first.resolved && <span className="badge">Resolved</span>}
                    </header>
                    {d.notes.map((n) => (
                      <div key={n.id} className="note">
                        <p className="muted small">
                          @{n.author.username}, {timeText(n.created_at)}
                          {late(n) && <span className="badge">After the merge</span>}
                        </p>
                        <Markdown text={n.body} base={projectBase} />
                      </div>
                    ))}
                  </article>
                );
              })}
            </div>
          </State>
        </>
      )}
    </div>
  );
}

function State<T>({
  value,
  empty,
  forge,
  children,
}: {
  value: Loaded<T[]> | null;
  empty: string;
  forge: string;
  children: React.ReactNode;
}) {
  if (value === null || value === "loading")
    return (
      <div aria-busy="true">
        <span className="sr-only">Loading from {forge}…</span>
        <span className="skeleton w-70" />
        <span className="skeleton w-55" />
        <span className="skeleton w-40" />
      </div>
    );
  if (!Array.isArray(value))
    return (
      <p className="error">
        Couldn't load this from {forge}: {value.error}
      </p>
    );
  if (value.length === 0) return <p className="muted">{empty}</p>;
  return <>{children}</>;
}
