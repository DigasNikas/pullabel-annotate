import { Link } from "react-router-dom";
import { api, type Answer, type Dataset } from "../api";
import { useLoad } from "../hooks";
import { useTerms } from "../terms";

// LabelDone is what the labeling page shows once the rater has answered every
// MR: a summary of their own answers (never anyone else's, labeling stays
// blind) and where to go next.
export function LabelDone({ dataset, onUndo }: { dataset: Dataset; onUndo?: () => void }) {
  const items = dataset.progress.items;
  const t = useTerms();
  // Without the answers, the summary just leaves them out.
  const answers =
    useLoad(
      () => (items === 0 ? Promise.resolve([]) : api.get<Answer[]>(`/api/datasets/${dataset.id}/mine`).catch(() => [])),
      [dataset.id, items],
    ).data ?? null;

  if (items === 0)
    return (
      <section className="card done">
        <h2>This dataset has no {t.long} to label yet.</h2>
        <p className="muted">
          {dataset.can_manage ? `Find and add merged ${t.long} from the dataset's edit page.` : `Its owner hasn't added any ${t.long} yet.`}
        </p>
        <p className="row">
          {dataset.can_manage && (
            <Link to={`/datasets/${dataset.id}/edit#mrs`} className="button primary">
              Add {t.long}
            </Link>
          )}
          <Link to="/" className="button">
            Back to datasets
          </Link>
        </p>
      </section>
    );

  // Your answers per label, in the dataset's order, then any retired label you used.
  const counts = new Map<string, number>();
  let skipped = 0;
  for (const a of answers ?? []) {
    if (a.label === null) skipped++;
    else counts.set(a.label, (counts.get(a.label) ?? 0) + 1);
  }
  const order = [...dataset.keys.map((k) => k.key), ...[...counts.keys()].filter((k) => !dataset.keys.some((d) => d.key === k))];
  const used = order.filter((k) => counts.has(k));

  return (
    <section className="card done">
      <h2>
        <span className="done-check" aria-hidden="true">
          ✓
        </span>{" "}
        {skipped === 0 && answers ? `You've labeled all ${items} ${t.short}.` : "Nothing left to label."}
      </h2>
      {answers && used.length > 0 && (
        <ul className="done-tapes" aria-label="Your answers">
          {used.map((k) => (
            <li key={k}>
              <span className="tape">{k}</span> × {counts.get(k)}
            </li>
          ))}
          {skipped > 0 && (
            <li>
              <span className="tape slot">skipped</span> × {skipped}
            </li>
          )}
        </ul>
      )}
      {skipped > 0 && (
        <p className="muted">
          You skipped {skipped}. You can still label {skipped === 1 ? "it" : "them"} from Your labels.
        </p>
      )}
      <p className="row done-actions">
        <Link to={`/datasets/${dataset.id}/mine`} className="button primary">
          Review your labels
        </Link>
        {dataset.can_manage && (
          <Link to={`/datasets/${dataset.id}/progress`} className="button">
            See progress
          </Link>
        )}
        <Link to="/" className="button">
          Back to datasets
        </Link>
        {onUndo && (
          <button type="button" className="link" onClick={onUndo}>
            <kbd>u</kbd>Undo your last answer
          </button>
        )}
      </p>
    </section>
  );
}
