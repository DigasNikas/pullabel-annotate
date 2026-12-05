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
  if (!list) return <p className="muted">Loading…</p>;

  return (
    <>
      <div className="row spread">
        <h1>Datasets</h1>
        <Link to="/datasets/new">New dataset</Link>
      </div>
      {list.length === 0 ? (
        <p className="muted">No datasets yet. Create one, or ask a dataset owner to add you.</p>
      ) : (
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>Role</th>
              <th>Complete</th>
              <th>Yours</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.map((d) => (
              <tr key={d.id}>
                <td>{d.name}</td>
                <td className="muted">{d.role}</td>
                <td>
                  {d.progress.complete}/{d.progress.items}
                </td>
                <td>{d.progress.mine}</td>
                <td className="row">
                  {d.role !== "admin" && <Link to={`/datasets/${d.id}/label`}>Label</Link>}
                  {d.role !== "rater" && (
                    <>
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
