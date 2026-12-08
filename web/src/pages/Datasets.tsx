import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api, type DatasetSummary } from "../api";

export default function Datasets() {
  const [list, setList] = useState<DatasetSummary[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api
      .get<DatasetSummary[]>("/api/datasets")
      .then(setList)
      .catch((e) => setError(String(e)));
  }, []);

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
            A dataset is a set of merged MRs, the labels to choose from, and the people who label. Create one, or ask a
            dataset owner to add you as a rater.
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
  const { items, mine, raters } = d.progress;
  const done = items > 0 && mine >= items;
  const started = `${raters} ${raters === 1 ? "person has" : "people have"} started`;
  return (
    <li className="dataset-row">
      <div className="dataset-name">
        <h2>{d.name}</h2>
        <p className="muted small">{roleText[d.role as keyof typeof roleText] ?? d.role}</p>
      </div>
      <div className="dataset-progress">
        {items === 0 ? (
          <p className="muted">No merge requests yet</p>
        ) : d.can_rate ? (
          <>
            <div
              className="bar"
              role="progressbar"
              aria-label={`Your progress in ${d.name}`}
              aria-valuemin={0}
              aria-valuemax={items}
              aria-valuenow={mine}
            >
              <span style={{ width: `${Math.round((100 * Math.min(mine, items)) / items)}%` }} />
            </div>
            <p className="small">
              <span>{done ? `All ${items} labeled` : `${mine} of ${items} labeled`}</span>{" "}
              <span className="muted">{started}</span>
            </p>
          </>
        ) : (
          <p className="small">
            <span>
              {items} {items === 1 ? "merge request" : "merge requests"}
            </span>{" "}
            <span className="muted">{started}</span>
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
            Add merge requests
          </Link>
        )}
        {d.can_manage && (
          <span className="manage">
            <Link to={`/datasets/${d.id}/progress`}>Progress</Link>
            <Link to={`/datasets/${d.id}/edit`}>Edit</Link>
            <a href={`/api/datasets/${d.id}/export`}>Export</a>
          </span>
        )}
      </div>
    </li>
  );
}
