import { useState } from "react";
import { Link } from "react-router-dom";
import { api, type DatasetSummary } from "../api";
import { base } from "../base";
import { Bar } from "../components/Bar";
import { useLoad } from "../hooks";
import { useTerms } from "../terms";

export default function Datasets() {
  const t = useTerms();
  const { data: list, error } = useLoad(() => api.get<DatasetSummary[]>("/api/datasets"), []);

  if (error) return <p className="error">{error}</p>;
  if (!list)
    return (
      <>
        <h1>Datasets</h1>
        <div className="card" aria-busy="true">
          <span className="sr-only">Loading…</span>
          <span className="skeleton w-40" />
          <span className="skeleton w-70" />
          <span className="skeleton w-55" />
        </div>
      </>
    );

  return (
    <>
      <div className="row spread">
        <h1>Datasets</h1>
        {/* With no datasets, the empty state below carries the button. */}
        {list.length > 0 && (
          <Link to="/datasets/new" className="button primary">
            New dataset
          </Link>
        )}
      </div>
      {list.length === 0 ? (
        <div className="card empty">
          <h2>No datasets yet</h2>
          <p className="muted">
            A dataset is a set of merged {t.short}, the labels to choose from, and the people who label. Create one, or ask a dataset owner
            to add you as a rater.
          </p>
          <Link to="/datasets/new" className="button primary">
            New dataset
          </Link>
        </div>
      ) : (
        <ul className="dataset-list">
          {list.map((d) => (
            <DatasetRow key={d.id} d={d} />
          ))}
        </ul>
      )}
    </>
  );
}

const roleText = { owner: "You own it", admin: "You're an admin", rater: "You're a rater" } as const;

// DatasetRow is one dataset in the list: its name and your part in it, your
// progress, and what you can do next. Labeling comes first.
function DatasetRow({ d }: { d: DatasetSummary }) {
  const t = useTerms();
  const { items, mine, raters, left } = d.progress;
  const done = items > 0 && left === 0;
  const skipped = items - mine - left;
  const answers = raters ? `answers from ${raters} ${raters === 1 ? "person" : "people"}` : "no answers yet";
  // Why there's no export yet, once asked.
  const [why, setWhy] = useState(false);
  const locked = `Export opens once you've labeled or skipped every ${t.one}: it shows everyone's labels.`;
  return (
    <li className="dataset-row">
      <div className="dataset-name">
        <h2>{d.name}</h2>
        <p className="muted small">{roleText[d.role as keyof typeof roleText] ?? d.role}</p>
      </div>
      <div className="dataset-progress">
        {items === 0 ? (
          <p className="muted">No {t.long} yet</p>
        ) : d.can_rate ? (
          <>
            <Bar label={`Your progress in ${d.name}`} value={items - left} max={items} />
            <p className="small">
              <span>{mine === items ? `All ${items} labeled` : `${mine} of ${items} labeled${skipped ? `, ${skipped} skipped` : ""}`}</span>{" "}
              <span className="muted">{answers}</span>
            </p>
          </>
        ) : (
          <p className="small">
            <span>
              {items} {items === 1 ? t.longOne : t.long}
            </span>{" "}
            <span className="muted">{answers}</span>
          </p>
        )}
      </div>
      <div className="dataset-actions">
        {d.can_rate &&
          items > 0 &&
          (done ? (
            <Link to={`/datasets/${d.id}/mine`} className="button">
              Your labels
            </Link>
          ) : (
            <Link to={`/datasets/${d.id}/label`} className="button primary">
              Label
            </Link>
          ))}
        {items === 0 && d.can_manage && (
          <Link to={`/datasets/${d.id}/edit#mrs`} className="button">
            Add {t.long}
          </Link>
        )}
        {d.can_manage && (
          <span className="manage">
            <Link to={`/datasets/${d.id}/progress`}>Progress</Link>
            <Link to={`/datasets/${d.id}/edit`}>Edit</Link>
            {d.can_export ? (
              <a href={`${base()}/api/datasets/${d.id}/export`}>Export</a>
            ) : (
              <button type="button" className="link muted" aria-expanded={why} title={locked} onClick={() => setWhy(!why)}>
                Export
              </button>
            )}
          </span>
        )}
      </div>
      {why && <p className="muted small">{locked}</p>}
    </li>
  );
}
