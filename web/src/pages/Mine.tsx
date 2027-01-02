import { useState } from "react";
import { useTerms } from "../terms";
import { useParams } from "react-router-dom";
import { BackLink } from "../components/BackLink";
import { api, ApiError, type Answer, type Dataset } from "../api";
import { pageOf, Pager } from "../components/Pager";
import { Title } from "../components/Title";
import { projectName } from "../forge";
import { mrKey as refKey, useLoad, useMRDetails } from "../hooks";

// Mine lists the rater's own labels and skips in a dataset, so they can change
// their mind: pick another label, label something they skipped, or take an
// answer back so the MR returns to their queue. Only ever their own answers.
export default function Mine() {
  const { id } = useParams();
  const t = useTerms();
  const loaded = useLoad(() => Promise.all([api.get<Dataset>(`/api/datasets/${id}`), api.get<Answer[]>(`/api/datasets/${id}/mine`)]), [id]);
  const [dataset, answers] = loaded.data ?? [null, null];
  const [failed, setError] = useState<string | null>(null);
  const error = failed ?? loaded.error;
  const [page, setPage] = useState(0);
  const setAnswers = (f: (list: Answer[]) => Answer[]) => loaded.setData((d) => d && [d[0], f(d[1])]);

  // Titles come from the forge, in the browser, for the page on screen only.
  const shown = answers ? pageOf(answers, page) : [];
  const mrs = useMRDetails(shown);

  const path = (a: Answer) => `/api/datasets/${id}/items/${a.project_id}/${a.mr_iid}`;
  const update = (a: Answer, change: Partial<Answer> | null) =>
    setAnswers((list) => list.flatMap((x) => (refKey(x) !== refKey(a) ? [x] : change === null ? [] : [{ ...x, ...change }])));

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
  // What the dataset keeps from raters stays hidden here too.
  const showTitle = !dataset.hidden.includes("title");
  const showLinks = !dataset.hidden.includes("forge_links");
  const several = new Set([...dataset.source_project_ids, ...answers.map((a) => a.project_id)]).size > 1;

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
              const known = m && m !== "noaccess" ? m : null;
              const number = `${several && known ? projectName(known.web_url) : ""}${t.ref}${a.mr_iid}`;
              const name = known && (showTitle ? <Title text={known.title} /> : number);
              const retired = dataset.keys.some((k) => k.key === a.label && k.retired);
              // Every row has the same buttons in the same places, so that
              // none moves under the pointer when the answer changes.
              const choice = (what: string, chosen: boolean, op: () => Promise<unknown>, change: Partial<Answer>) => (
                <button key={what} type="button" aria-pressed={chosen} onClick={() => void (chosen || run(op, () => update(a, change)))}>
                  {what}
                </button>
              );
              return (
                <li key={refKey(a)}>
                  <div className="answer-mr">
                    {m === undefined && <span className="muted">Loading…</span>}
                    {m === "noaccess" && (
                      <span className="muted">
                        You can't open this {t.one} on {t.name}
                      </span>
                    )}
                    {known &&
                      (showLinks ? (
                        <a href={known.web_url} target="_blank" rel="noopener noreferrer">
                          {name}
                        </a>
                      ) : (
                        <span>{name}</span>
                      ))}{" "}
                    {showTitle && <span className="muted">{number}</span>}
                  </div>
                  <div className="row">
                    {a.skipped ? <span className="muted">Skipped</span> : <span className="tape">{a.label}</span>}
                    {retired && <span className="muted small">retired</span>}
                  </div>
                  <div className="row answer-actions">
                    {keys.map((k) =>
                      choice(k.key, !a.skipped && k.key === a.label, () => api.send("PUT", `${path(a)}/label`, { key: k.key }), {
                        label: k.key,
                        skipped: false,
                      }),
                    )}
                    {choice("Skip", a.skipped, () => api.send("POST", `${path(a)}/skip`), { label: null, skipped: true })}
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
