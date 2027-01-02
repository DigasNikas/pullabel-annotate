import { useState } from "react";
import type { MergedMR } from "../forge";
import { authorsOf, hasFilters, type MRFilters } from "../mrFilters";
import { useTerms } from "../terms";

// FinderFilters narrows the MRs a search found, before sampling: by title,
// by what they have (a description, comments, a size), and by author. It's a
// disclosure like the dataset's Advanced: closed, it says how many are kept.
// Only a left-out author is struck through: an unticked requirement just
// doesn't apply.
export function FinderFilters({
  mrs,
  filters: f,
  onChange,
  matched,
  unknown,
  reading,
}: {
  mrs: MergedMR[];
  filters: MRFilters;
  onChange: (f: MRFilters) => void;
  matched: number;
  unknown: number;
  reading: { done: number; total: number } | null;
}) {
  const t = useTerms();
  const [open, setOpen] = useState(hasFilters(f));
  const set = (over: Partial<MRFilters>) => onChange({ ...f, ...over });
  const authors = authorsOf(mrs);
  const out = new Set(f.leftOutAuthors);
  const mrsText = (n: number) => `${n} ${n === 1 ? t.one : t.short}`;
  const state = reading
    ? `Reading counts from ${t.name}: ${reading.done} of ${reading.total}…`
    : hasFilters(f)
      ? `${matched} of ${mrs.length} match`
      : `All ${mrs.length} kept`;

  return (
    <details className="disclosure finder-narrow" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        <span className="disclosure-title">Narrow them down</span>
        <span className="disclosure-state">{state}</span>
      </summary>
      <div className="option-groups">
        <fieldset>
          <legend>Title</legend>
          <div className="option-field">
            <label htmlFor="title-words" className="sr-only">
              Title
            </label>
            <select
              aria-label="Title filter"
              value={f.title.mode}
              onChange={(e) => set({ title: { ...f.title, mode: e.target.value as MRFilters["title"]["mode"] } })}
            >
              <option value="exclude">doesn't contain</option>
              <option value="include">contains</option>
            </select>
            <input
              id="title-words"
              value={f.title.text}
              onChange={(e) => set({ title: { ...f.title, text: e.target.value } })}
              placeholder="Bump, Revert, WIP"
            />
          </div>
          <span className="option-hint">Words separated by commas; any one of them counts. {t.ref}12 is the one with that number.</span>
        </fieldset>

        <fieldset>
          <legend>What they have</legend>
          <label className="option">
            <input type="checkbox" checked={f.description} onChange={(e) => set({ description: e.target.checked })} />
            <span className="option-name">Has a description</span>
            <span className="option-hint">Some text under the title</span>
          </label>
          <div className="option">
            <input
              id="has-comments"
              type="checkbox"
              checked={f.comments.on}
              onChange={(e) => set({ comments: { ...f.comments, on: e.target.checked } })}
            />
            <label htmlFor="has-comments" className="option-name">
              Has comments
            </label>
            <span className="option-hint">
              {f.comments.on ? (
                <>
                  at least{" "}
                  <input
                    aria-label="Minimum comments"
                    type="number"
                    min={1}
                    value={f.comments.min}
                    onChange={(e) => set({ comments: { ...f.comments, min: Math.max(1, Number(e.target.value) || 1) } })}
                  />
                </>
              ) : (
                "From before or after the merge"
              )}
            </span>
          </div>
          <div className="option-field files">
            <span className="option-name">Files changed</span>
            <input
              aria-label="Fewest files"
              type="number"
              min={0}
              placeholder="any"
              value={f.files.min}
              onChange={(e) => set({ files: { ...f.files, min: e.target.value } })}
            />
            to
            <input
              aria-label="Most files"
              type="number"
              min={0}
              placeholder="any"
              value={f.files.max}
              onChange={(e) => set({ files: { ...f.files, max: e.target.value } })}
            />
          </div>
        </fieldset>

        {authors.length > 1 && (
          <fieldset className="narrow-authors">
            <legend>Authors</legend>
            {authors.map((a) => (
              <label key={a.id} className={out.has(a.id) ? "option off" : "option"}>
                <input
                  type="checkbox"
                  checked={!out.has(a.id)}
                  aria-label={`${a.username} (${a.count})`}
                  onChange={(e) =>
                    set({ leftOutAuthors: e.target.checked ? f.leftOutAuthors.filter((id) => id !== a.id) : [...f.leftOutAuthors, a.id] })
                  }
                />
                <span className="option-name">{a.username}</span>
                <span className="option-hint">{mrsText(a.count)}</span>
              </label>
            ))}
          </fieldset>
        )}
      </div>

      <p className="narrow-count" role="status">
        {reading ? (
          <span className="muted">{state}</span>
        ) : (
          <>
            <strong>
              {matched} of {mrs.length} match.
            </strong>
            {unknown > 0 && (
              <span className="muted">
                {" "}
                {unknown} left out because {t.name} didn't say {unknown === 1 ? "its" : "their"} count.
              </span>
            )}
          </>
        )}
      </p>
    </details>
  );
}
