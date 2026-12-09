import { useEffect, useState } from "react";
import { useTerms } from "../terms";
import { useParams } from "react-router-dom";
import { BackLink } from "../components/BackLink";
import { api, ApiError, type Answer, type Dataset } from "../api";
import { pageOf, Pager } from "../components/Pager";
import { getMR, type MergedMR } from "../forge";
import { forgeLookups } from "../limit";

const refKey = (a: { project_id: number; mr_iid: number }) => `${a.project_id}/${a.mr_iid}`;

// Mine lists the rater's own labels and skips in a dataset, so they can change
// their mind: pick another label, label something they skipped, or take an
// answer back so the MR returns to their queue. Only ever their own answers.
export default function Mine() {
  const { id } = useParams();
  const t = useTerms();
  const [dataset, setDataset] = useState<Dataset | null>(null);
  const [answers, setAnswers] = useState<Answer[] | null>(null);
  const [mrs, setMRs] = useState<Record<string, MergedMR | "noaccess">>({});
  const [error, setError] = useState<string | null>(null);
  const [page, setPage] = useState(0);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.get<Dataset>(`/api/datasets/${id}`), api.get<Answer[]>(`/api/datasets/${id}/mine`)]).then(
      ([d, a]) => {
        if (cancelled) return;
        setDataset(d);
        setAnswers(a);
      },
      (e) => !cancelled && setError(String(e)),
    );
    return () => {
      cancelled = true;
    };
  }, [id]);

  // Titles come from the forge, in the browser, for the page on screen only,
  // a few requests at a time.
  const shown = answers ? pageOf(answers, page) : [];
  const shownKeys = shown.map(refKey).join(",");
  useEffect(() => {
    let cancelled = false;
    for (const x of shown) {
      if (mrs[refKey(x)]) continue;
      forgeLookups(() => (cancelled ? Promise.resolve(null) : getMR(x.project_id, x.mr_iid))).then(
        (m) => m && !cancelled && setMRs((prev) => ({ ...prev, [refKey(x)]: m })),
        () => !cancelled && setMRs((prev) => ({ ...prev, [refKey(x)]: "noaccess" })),
      );
    }
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shownKeys]);

  const path = (a: Answer) => `/api/datasets/${id}/items/${a.project_id}/${a.mr_iid}`;
  const update = (a: Answer, change: Partial<Answer> | null) =>
    setAnswers((list) => (list ?? []).flatMap((x) => (refKey(x) !== refKey(a) ? [x] : change === null ? [] : [{ ...x, ...change }])));

  async function run(op: () => Promise<unknown>, after: () => void) {
    setError(null);
    try {
      await op();
      after();
    } catch (e) {
      setError(
        e instanceof ApiError && e.status === 409 ? "That label was retired meanwhile. Reload to see the current labels." : String(e),
      );
    }
  }

  if (!dataset || !answers) return error ? <p className="error">{error}</p> : <p className="muted">Loading…</p>;
  const keys = dataset.keys.filter((k) => !k.retired);

  return (
    <>
      <BackLink to={`/datasets/${id}/label`}>Labeling</BackLink>
      <h1>Your labels in {dataset.name}</h1>
      <p className="muted">
        Only you see this list. Change a label, label something you skipped, or take an answer back to see the {t.one} in your queue again.
      </p>
      {error && <p className="error">{error}</p>}
      {answers.length === 0 ? (
        <p className="muted">You haven't labeled or skipped anything in this dataset yet.</p>
      ) : (
        <>
          <Pager page={page} total={answers.length} onPage={setPage} />
          <ul className="answers">
            {shown.map((a) => {
              const m = mrs[refKey(a)];
              return (
                <li key={refKey(a)}>
                  <div className="answer-mr">
                    {m === undefined && <span className="muted">Loading…</span>}
                    {m === "noaccess" && (
                      <span className="muted">
                        You can't open this {t.one} on {t.name}
                      </span>
                    )}
                    {m && m !== "noaccess" && (
                      <a href={m.web_url} target="_blank" rel="noopener noreferrer">
                        {m.title}
                      </a>
                    )}
                    <span className="muted">
                      {" "}
                      {t.ref}
                      {a.mr_iid}
                    </span>
                  </div>
                  <div className="row">{a.skipped ? <span className="muted">Skipped</span> : <span className="tape">{a.label}</span>}</div>
                  <div className="row answer-actions">
                    {keys
                      .filter((k) => a.skipped || k.key !== a.label)
                      .map((k) => (
                        <button
                          key={k.key}
                          type="button"
                          onClick={() =>
                            run(
                              () => api.send("PUT", `${path(a)}/label`, { key: k.key }),
                              () => update(a, { label: k.key, skipped: false }),
                            )
                          }
                        >
                          {k.key}
                        </button>
                      ))}
                    {!a.skipped && (
                      <button
                        type="button"
                        onClick={() =>
                          run(
                            () => api.send("POST", `${path(a)}/skip`),
                            () => update(a, { label: null, skipped: true }),
                          )
                        }
                      >
                        Skip
                      </button>
                    )}
                    <button
                      type="button"
                      className="link"
                      onClick={() =>
                        run(
                          () => api.send("DELETE", `${path(a)}/${a.skipped ? "skip" : "label"}`),
                          () => update(a, null),
                        )
                      }
                    >
                      Take back
                    </button>
                  </div>
                </li>
              );
            })}
          </ul>
        </>
      )}
    </>
  );
}
