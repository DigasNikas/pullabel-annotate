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
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>Role</th>
              <th>You've labeled</th>
              <th>People labeling</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.map((d) => (
              <tr key={d.id}>
                <td>{d.name}</td>
                <td className="muted">{d.role}</td>
                <td className="num">{`${d.progress.mine} of ${d.progress.items}`}</td>
                <td className="num">{d.progress.raters}</td>
                <td className="row actions">
                  {d.can_rate && <Link to={`/datasets/${d.id}/label`}>Label</Link>}
                  {d.can_manage && (
                    <>
                      <Link to={`/datasets/${d.id}/progress`}>Progress</Link>
                      <Link to={`/datasets/${d.id}/add`}>Add MRs</Link>
                      <Link to={`/datasets/${d.id}/edit`}>Edit</Link>
                      <a href={`/api/datasets/${d.id}/export`}>Export</a>
                    </>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  );
}
