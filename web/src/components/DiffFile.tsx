import { useEffect, useMemo, useState } from "react";
import { useTerms } from "../terms";
import { highlightLines, languageFor } from "../diff/highlight";
import { contextAfter, contextBetween, parseDiff, sideBySide, stats, type Gap, type Hunk, type Line } from "../diff/parse";
import { getRawFile, type FileDiff } from "../forge";

export type ViewMode = "unified" | "split";

const BIG = 400; // diff lines; bigger files start folded

type Props = {
  file: FileDiff;
  projectId: number;
  headSha: string;
  mode: ViewMode;
  open: boolean;
  viewed: boolean;
  onToggle: () => void;
  onViewed: (v: boolean) => void;
};

export function fileTitle(f: FileDiff) {
  return f.deleted_file ? f.old_path : f.new_path;
}

export function fileStats(f: FileDiff) {
  return stats(parseDiff(f.diff ?? ""));
}

export function startsFolded(f: FileDiff) {
  return (f.diff ?? "").split("\n").length > BIG || !!f.collapsed || !!f.generated_file;
}

// DiffFile shows one file's change: a header with its path and counts, and
// its diff, unified or side by side, coloured, with hidden context that can
// be shown from the file at the MR's head commit.
export function DiffFile({ file, projectId, headSha, mode, open, viewed, onToggle, onViewed }: Props) {
  const t = useTerms();
  const hunks = useMemo(() => parseDiff(file.diff ?? ""), [file.diff]);
  const { added, removed } = useMemo(() => stats(hunks), [hunks]);
  const title = fileTitle(file);
  const lang = languageFor(title);
  const [colours, setColours] = useState<{ old: Map<number, string>; new: Map<number, string> } | null>(null);
  const [source, setSource] = useState<string[] | null>(null); // the new file, once context is asked for
  const [shown, setShown] = useState<Record<string, boolean>>({});
  const [error, setError] = useState<string | null>(null);

  // Colour old and new sides separately, each as one block, so multi-line
  // comments and strings come out right.
  useEffect(() => {
    if (!open || !hunks.length) return;
    let cancelled = false;
    const oldLines: Line[] = [];
    const newLines: Line[] = [];
    for (const h of hunks)
      for (const l of h.lines) {
        if (l.oldNo !== undefined) oldLines.push(l);
        if (l.newNo !== undefined) newLines.push(l);
      }
    Promise.all([
      highlightLines(
        oldLines.map((l) => l.text),
        lang,
      ),
      highlightLines(
        newLines.map((l) => l.text),
        lang,
      ),
    ]).then(([o, n]) => {
      if (cancelled) return;
      setColours({
        old: new Map(oldLines.map((l, i) => [l.oldNo!, o[i]])),
        new: new Map(newLines.map((l, i) => [l.newNo!, n[i]])),
      });
    });
    return () => {
      cancelled = true;
    };
  }, [open, hunks, lang]);

  const [sourceColours, setSourceColours] = useState<string[] | null>(null);
  async function showGap(key: string) {
    setError(null);
    try {
      let lines = source;
      if (!lines) {
        const text = await getRawFile(projectId, file.new_path, headSha);
        lines = text.replace(/\n$/, "").split("\n");
        setSource(lines);
        setSourceColours(await highlightLines(lines, lang));
      }
      setShown((s) => ({ ...s, [key]: true }));
    } catch {
      setError(`Couldn't load the rest of this file from ${t.name}.`);
    }
  }

  const html = (l: Line) => {
    if (l.kind === "meta") return null;
    const c = l.kind === "del" ? colours?.old.get(l.oldNo!) : colours?.new.get(l.newNo!);
    return c ?? null;
  };

  const gapRows = (key: string, gap: Gap | null, unknownEnd = false) => {
    if (!gap && !unknownEnd) return null;
    if (shown[key] && source) {
      const from = gap?.from ?? 1;
      const to = unknownEnd ? source.length : gap!.to;
      const offset = gap?.oldOffset ?? 0;
      const rows = [];
      for (let n = from; n <= to && n <= source.length; n++) {
        const line: Line = { kind: "context", text: source[n - 1], oldNo: n + offset, newNo: n };
        rows.push(<LineRow key={`${key}-${n}`} line={line} html={sourceColours?.[n - 1] ?? null} mode={mode} expanded />);
      }
      return rows;
    }
    const count = gap ? gap.to - gap.from + 1 : null;
    return (
      <tr className="gap">
        <td colSpan={mode === "split" ? 4 : 3}>
          <button type="button" className="link" onClick={() => showGap(key)}>
            {count ? `Show ${count} hidden line${count === 1 ? "" : "s"}` : "Show the rest of the file"}
          </button>
        </td>
      </tr>
    );
  };

  const kind = file.new_file ? "new" : file.deleted_file ? "deleted" : file.renamed_file ? "renamed" : null;
  const noDiff = !hunks.length;

  return (
    <section id={`file-${title}`} className="diff-file" aria-label={title}>
      <header className="diff-head">
        <div className="diff-name">
          <button type="button" className="link" aria-expanded={open} onClick={onToggle}>
            {open ? "▾" : "▸"}&nbsp;<code>{title}</code>
          </button>
          {kind && <span className={`badge ${kind}`}>{kind}</span>}
          {file.renamed_file && <span className="muted">renamed from {file.old_path}</span>}
        </div>
        <span className="counts">
          <span className="plus">+{added}</span> <span className="minus">−{removed}</span>
        </span>
        <label className="viewed">
          <input type="checkbox" checked={viewed} onChange={(e) => onViewed(e.target.checked)} /> Viewed
        </label>
      </header>
      {open &&
        (file.too_large ? (
          <p className="muted diff-note">
            This file's change is too large to show here. Open the {t.one} on {t.name} to see it.
          </p>
        ) : noDiff ? (
          <p className="muted diff-note">
            {file.renamed_file ? "Renamed without changes." : "No changes to show (binary file, or mode change only)."}
          </p>
        ) : (
          <div className="diff-scroll">
            <table className={`diff ${mode}`}>
              {mode === "split" ? (
                <colgroup>
                  <col className="col-ln" />
                  <col />
                  <col className="col-ln" />
                  <col />
                </colgroup>
              ) : (
                <colgroup>
                  <col className="col-ln" />
                  <col className="col-ln" />
                  <col />
                </colgroup>
              )}
              <tbody>
                {hunks.map((h, i) => (
                  <HunkRows
                    key={i}
                    hunk={h}
                    mode={mode}
                    html={html}
                    before={gapRows(`g${i}`, contextBetween(i === 0 ? null : hunks[i - 1], h))}
                  />
                ))}
                {/* A new or deleted file is in its change whole. */}
                {!file.deleted_file &&
                  !file.new_file &&
                  (source ? gapRows("end", contextAfter(hunks[hunks.length - 1], source.length)) : gapRows("end", null, true))}
              </tbody>
            </table>
            {error && <p className="error diff-note">{error}</p>}
          </div>
        ))}
    </section>
  );
}

function HunkRows({ hunk, mode, html, before }: { hunk: Hunk; mode: ViewMode; html: (l: Line) => string | null; before: React.ReactNode }) {
  return (
    <>
      {before}
      <tr className="hunk-head">
        <td colSpan={mode === "split" ? 4 : 3}>
          @@ −{hunk.oldStart},{hunk.oldLines} +{hunk.newStart},{hunk.newLines} @@ {hunk.section}
        </td>
      </tr>
      {mode === "unified"
        ? hunk.lines.map((l, i) => <LineRow key={i} line={l} html={html(l)} mode="unified" />)
        : sideBySide(hunk).map((r, i) => (
            <tr key={i}>
              <SideCells line={r.left} html={r.left ? html(r.left) : null} side="old" />
              <SideCells line={r.right} html={r.right ? html(r.right) : null} side="new" />
            </tr>
          ))}
    </>
  );
}

function Code({ line, html }: { line: Line; html: string | null }) {
  if (line.kind === "meta") return <span className="muted">{line.text}</span>;
  // html comes from highlight.js, which escapes the code it colours.
  return html !== null ? <span dangerouslySetInnerHTML={{ __html: html }} /> : <span>{line.text}</span>;
}

function LineRow({ line, html, mode, expanded }: { line: Line; html: string | null; mode: ViewMode; expanded?: boolean }) {
  if (mode === "split") {
    return (
      <tr className={expanded ? "expanded" : undefined}>
        <SideCells line={line} html={html} side="old" />
        <SideCells line={line} html={html} side="new" />
      </tr>
    );
  }
  const sign = line.kind === "add" ? "+" : line.kind === "del" ? "−" : " ";
  return (
    <tr className={`${line.kind}${expanded ? " expanded" : ""}`}>
      <td className="ln">{line.oldNo ?? ""}</td>
      <td className="ln">{line.newNo ?? ""}</td>
      <td className="code">
        <span className="sign" aria-hidden="true">
          {sign}
        </span>
        <Code line={line} html={html} />
      </td>
    </tr>
  );
}

function SideCells({ line, html, side }: { line?: Line; html: string | null; side: "old" | "new" }) {
  if (!line)
    return (
      <>
        <td className="ln empty" />
        <td className="code empty" />
      </>
    );
  const no = side === "old" ? line.oldNo : line.newNo;
  const cls = line.kind === "context" || line.kind === "meta" ? "context" : line.kind;
  return (
    <>
      <td className={`ln ${cls}`}>{no ?? ""}</td>
      <td className={`code ${cls}`}>
        <Code line={line} html={html} />
      </td>
    </>
  );
}
