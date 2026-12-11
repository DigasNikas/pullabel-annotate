import type { MergedMR } from "../forge";
import { authorsOf, type MRFilters } from "../mrFilters";
import { useTerms } from "../terms";

// FinderFilters narrows the MRs a search found, before sampling: by title,
// description, comments, size and author. It says how many match, and while
// it reads counts the search didn't bring, how far it is.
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
  const set = (over: Partial<MRFilters>) => onChange({ ...f, ...over });
  const authors = authorsOf(mrs);
  const out = new Set(f.leftOutAuthors);

  return (
    <fieldset className="finder-narrow">
      <legend>Narrow them down</legend>
      <div className="narrow-title">
        <label htmlFor="title-words">Title</label>
        <div className="row">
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
        <p className="muted small">Words separated by commas; any of them counts.</p>
      </div>

      <div className="narrow-checks">
        <label className="check">
          <input type="checkbox" checked={f.description} onChange={(e) => set({ description: e.target.checked })} />
          Has a description
        </label>
        <span className="check">
          <label className="check">
            <input type="checkbox" checked={f.comments.on} onChange={(e) => set({ comments: { ...f.comments, on: e.target.checked } })} />
            Has comments
          </label>
          {f.comments.on && (
            <>
              at least
              <input
                aria-label="Minimum comments"
                type="number"
                min={1}
                value={f.comments.min}
                onChange={(e) => set({ comments: { ...f.comments, min: Math.max(1, Number(e.target.value) || 1) } })}
              />
            </>
          )}
        </span>
        <span className="check files">
          Files changed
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
        </span>
      </div>

      {authors.length > 1 && (
        <div className="narrow-authors">
          <p className="small">Authors</p>
          <ul>
            {authors.map((a) => (
              <li key={a.id}>
                <label className="check">
                  <input
                    type="checkbox"
                    checked={!out.has(a.id)}
                    onChange={(e) =>
                      set({ leftOutAuthors: e.target.checked ? f.leftOutAuthors.filter((id) => id !== a.id) : [...f.leftOutAuthors, a.id] })
                    }
                  />
                  {a.username} ({a.count})
                </label>
              </li>
            ))}
          </ul>
        </div>
      )}

      <p className="narrow-count" role="status">
        {reading ? (
          <span className="muted">
            Reading counts from {t.name}: {reading.done} of {reading.total}…
          </span>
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
    </fieldset>
  );
}
