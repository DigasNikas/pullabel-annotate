import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api, type Dataset, type MRProgress, type ProgressReport } from "../api";
import { getMR, getUser, listMembers, type MergedMR } from "../gitlab";

const SHOWN = 20; // MRs listed per section; the counts cover all of them

type Person = { id: number; username: string | null; listed: boolean };

// Progress shows a dataset's owner how far labeling has got: who is done,
// which MRs nobody has labeled, and which ones people skip or can't open.
// Counts only: it never shows what anyone answered.
export default function Progress() {
  const { id } = useParams();
  const [dataset, setDataset] = useState<Dataset | null>(null);
  const [report, setReport] = useState<ProgressReport | null>(null);
  const [people, setPeople] = useState<Person[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      const [d, r] = await Promise.all([
        api.get<Dataset>(`/api/datasets/${id}`),
        api.get<ProgressReport>(`/api/datasets/${id}/progress`),
      ]);
      if (cancelled) return;
      setDataset(d);
      setReport(r);
      // Who is expected to label: the dataset's groups and people, as GitLab
      // has them now, plus anyone who answered and has since left the list.
      const byId = new Map<number, Person>();
      const lists = await Promise.all(
        d.members.map(async (m) => {
          if (m.kind === "group") return listMembers({ kind: "group", ref: m.ref }, "").catch(() => []);
          const u = await getUser(Number(m.ref)).catch(() => null);
          return [{ id: Number(m.ref), username: u?.username ?? null }];
        }),
      );
      for (const u of lists.flat()) byId.set(u.id, { id: u.id, username: u.username, listed: true });
      for (const x of r.raters) {
        if (byId.has(x.rater_id)) continue;
        const u = await getUser(x.rater_id).catch(() => null);
        byId.set(x.rater_id, { id: x.rater_id, username: u?.username ?? null, listed: false });
      }
      if (!cancelled) setPeople([...byId.values()]);
    })().catch((e) => !cancelled && setError(String(e)));
    return () => {
      cancelled = true;
    };
  }, [id]);

  if (!dataset || !report) return error ? <p className="error">{error}</p> : <p className="muted">Loading…</p>;

  const answers = new Map(report.raters.map((x) => [x.rater_id, x]));
  const unlabeled = report.mrs.filter((m) => m.labels === 0);
  const oftenSkipped = report.mrs.filter((m) => m.skips >= 2).sort((a, b) => b.skips - a.skips);
  const blocked = report.mrs.filter((m) => m.no_access > 0).sort((a, b) => b.no_access - a.no_access);
  const finished = (people ?? []).filter((p) => {
    const a = answers.get(p.id);
    return p.listed && a && a.labeled + a.skipped >= report.items;
  }).length;
  const listed = (people ?? []).filter((p) => p.listed).length;

  return (
    <>
      <div className="row spread">
        <h1>Progress of {dataset.name}</h1>
        <Link to="/">Back to datasets</Link>
      </div>
      <p>
        {unlabeled.length} of {report.items} MRs {unlabeled.length === 1 ? "has" : "have"} no labels yet.
        {people && ` ${finished} of ${listed} ${listed === 1 ? "person" : "people"} listed ${finished === 1 ? "has" : "have"} finished.`}
      </p>
      <p className="muted">Counts only. What people answered stays in the export.</p>
      {error && <p className="error">{error}</p>}

      <h2>People</h2>
      {!people ? (
        <p className="muted">Loading the raters from GitLab…</p>
      ) : people.length === 0 ? (
        <p className="muted">Nobody is listed as a rater yet. Add groups or people on the dataset's edit page.</p>
      ) : (
        <table aria-label="Raters">
          <thead>
            <tr>
              <th>Rater</th>
              <th>Labeled</th>
              <th>Skipped</th>
              <th>Status</th>
            </tr>
          </thead>
          <tbody>
            {[...people]
              .sort((a, b) => (a.username ?? "").localeCompare(b.username ?? ""))
              .map((p) => {
                const a = answers.get(p.id) ?? { labeled: 0, skipped: 0 };
                const left = report.items - a.labeled - a.skipped;
                const status = !p.listed
                  ? "No longer listed"
                  : left <= 0
                    ? "Finished"
                    : a.labeled + a.skipped === 0
                      ? "Not started"
                      : `${left} left`;
                return (
                  <tr key={p.id}>
                    <td>{p.username ? `@${p.username}` : `user #${p.id}`}</td>
                    <td className="num">{a.labeled}</td>
                    <td className="num">{a.skipped}</td>
                    <td className={status === "Finished" ? undefined : "muted"}>{status}</td>
                  </tr>
                );
              })}
          </tbody>
        </table>
      )}

      <MRSection title="No labels yet" mrs={unlabeled} empty="Every MR has at least one label." note={() => ""} />
      <MRSection
        title="Skipped by 2 or more people"
        mrs={oftenSkipped}
        empty="No MR has been skipped by more than one person."
        note={(m) => `${m.skips} skipped, ${m.labels} labeled`}
      />
      <MRSection
        title="Some people couldn't open them"
        mrs={blocked}
        empty="Everyone could open every MR they reached."
        note={(m) => `${m.no_access} couldn't open it on GitLab`}
      />
    </>
  );
}

function MRSection({ title, mrs, empty, note }: { title: string; mrs: MRProgress[]; empty: string; note: (m: MRProgress) => string }) {
  const [details, setDetails] = useState<Record<string, MergedMR | "noaccess">>({});
  const shown = mrs.slice(0, SHOWN);
  const key = (m: MRProgress) => `${m.project_id}/${m.mr_iid}`;
  const shownKeys = shown.map(key).join(",");

  // Titles come from GitLab, in the browser, for the MRs on screen only.
  useEffect(() => {
    let cancelled = false;
    for (const m of shown) {
      getMR(m.project_id, m.mr_iid).then(
        (d) => !cancelled && setDetails((p) => ({ ...p, [key(m)]: d })),
        () => !cancelled && setDetails((p) => ({ ...p, [key(m)]: "noaccess" })),
      );
    }
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shownKeys]);

  return (
    <section className="progress-section" aria-label={title}>
      <h2>
        {title} <span className="muted">· {mrs.length}</span>
      </h2>
      {mrs.length === 0 ? (
        <p className="muted">{empty}</p>
      ) : (
        <ul className="mr-list">
          {shown.map((m) => {
            const d = details[key(m)];
            return (
              <li key={key(m)}>
                <span>
                  {d && d !== "noaccess" ? (
                    <a href={d.web_url} target="_blank" rel="noopener noreferrer">
                      {d.title}
                    </a>
                  ) : (
                    <span className="muted">{d === "noaccess" ? "You can't open this MR on GitLab" : "Loading…"}</span>
                  )}{" "}
                  <span className="muted">!{m.mr_iid}</span>
                </span>
                <span className="muted">{note(m)}</span>
              </li>
            );
          })}
          {mrs.length > SHOWN && <li className="muted">and {mrs.length - SHOWN} more</li>}
        </ul>
      )}
    </section>
  );
}
