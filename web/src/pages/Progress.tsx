import { useEffect, useState } from "react";
import { useTerms } from "../terms";
import { useParams } from "react-router-dom";
import { api, type Dataset, type MRProgress, type ProgressReport } from "../api";
import { BackLink } from "../components/BackLink";
import { Bar } from "../components/Bar";
import { pageOf, Pager } from "../components/Pager";
import { Section } from "../components/Section";
import { getMR, getUser, listMembers, type MergedMR } from "../forge";
import { forgeLookups } from "../limit";

type Person = { id: number; username: string | null; listed: boolean };

// Progress shows a dataset's owner how far labeling has got: who is done,
// which merge requests nobody has labeled, and which ones people skip or
// can't open. Counts only: it never shows what anyone answered. Long lists
// are paged, and titles are fetched from GitLab for the page on screen only.
export default function Progress() {
  const { id } = useParams();
  const t = useTerms();
  const [dataset, setDataset] = useState<Dataset | null>(null);
  const [report, setReport] = useState<ProgressReport | null>(null);
  const [people, setPeople] = useState<Person[] | null>(null);
  const [peoplePage, setPeoplePage] = useState(0);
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
      if (!cancelled) setPeople([...byId.values()].sort((a, b) => (a.username ?? "").localeCompare(b.username ?? "")));
    })().catch((e) => !cancelled && setError(String(e)));
    return () => {
      cancelled = true;
    };
  }, [id]);

  if (!dataset || !report) return error ? <p className="error">{error}</p> : <p className="muted">Loading…</p>;

  const answers = new Map(report.raters.map((x) => [x.rater_id, x]));
  const unlabeled = report.mrs.filter((m) => m.labels === 0);
  const labeled = report.items - unlabeled.length;
  const oftenSkipped = report.mrs.filter((m) => m.skips >= 2).sort((a, b) => b.skips - a.skips);
  const blocked = report.mrs.filter((m) => m.no_access > 0).sort((a, b) => b.no_access - a.no_access);
  const listed = (people ?? []).filter((p) => p.listed);
  const finished = listed.filter((p) => {
    const a = answers.get(p.id);
    return a && a.labeled + a.skipped >= report.items;
  }).length;

  return (
    <div className="dataset-page">
      <BackLink />
      <h1>Progress of {dataset.name}</h1>

      <Section title="Overview" intro="Counts only. What people answered stays in the export.">
        <div className="overview">
          <div>
            <Bar label="Merge requests with a label" value={labeled} max={report.items} />
            <p>
              {labeled} of {report.items} have at least one label
            </p>
          </div>
          <div>
            <Bar label="People finished" value={people ? finished : 0} max={listed.length} />
            <p>
              {people
                ? `${finished} of ${listed.length} ${listed.length === 1 ? "person" : "people"} finished`
                : `Loading the raters from ${t.name}…`}
            </p>
          </div>
        </div>
        <p className="muted small">
          <a href={`/api/datasets/${dataset.id}/export`}>Export the labels</a>, or{" "}
          <a href={`/api/datasets/${dataset.id}/export?history=1`}>with every earlier answer</a>: changed and taken-back
          answers too, with when they were replaced.
        </p>
        {error && <p className="error">{error}</p>}
      </Section>

      <Section
        title={
          <>
            People <span className="count">{listed.length} listed</span>
          </>
        }
        intro="Everyone expected to label, and anyone who answered before being taken off the list."
        label="People"
        aside={people && <Pager page={peoplePage} total={people.length} onPage={setPeoplePage} />}
      >
        {!people ? (
          <p className="muted">Loading the raters from {t.name}…</p>
        ) : people.length === 0 ? (
          <p className="muted">Nobody is listed as a rater yet. Add groups or people on the dataset's edit page.</p>
        ) : (
          <>
            <table aria-label="Raters" className="plain">
              <thead>
                <tr>
                  <th>Rater</th>
                  <th className="num">Labeled</th>
                  <th className="num">Skipped</th>
                  <th>Status</th>
                </tr>
              </thead>
              <tbody>
                {pageOf(people, peoplePage).map((p) => {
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
                      <td className={status === "Finished" ? "done" : "muted"}>{status}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </>
        )}
      </Section>

      <MRSection
        title="No labels yet"
        intro="Nobody has labeled these yet."
        mrs={unlabeled}
        empty={`All ${report.items} have at least one label.`}
        note={() => ""}
      />
      <MRSection
        title="Skipped by 2 or more people"
        intro={`Often a sign a ${t.longOne} is hard to judge, or too big.`}
        mrs={oftenSkipped}
        empty="None has been skipped by more than one person."
        note={(m) => `${m.skips} skipped, ${m.labels} labeled`}
      />
      <MRSection
        title="Some people couldn't open them"
        intro={`Raters without access to the ${t.project} on ${t.name} have to skip these. Check their access.`}
        mrs={blocked}
        empty="Everyone could open every one they reached."
        note={(m) => `${m.no_access} couldn't open it on ${t.name}`}
      />
    </div>
  );
}

function MRSection({
  title,
  intro,
  mrs,
  empty,
  note,
}: {
  title: string;
  intro: string;
  mrs: MRProgress[];
  empty: string;
  note: (m: MRProgress) => string;
}) {
  const t = useTerms();
  const [page, setPage] = useState(0);
  const [details, setDetails] = useState<Record<string, MergedMR | "noaccess">>({});
  const shown = pageOf(mrs, page);
  const key = (m: MRProgress) => `${m.project_id}/${m.mr_iid}`;
  const shownKeys = shown.map(key).join(",");

  // Titles come from GitLab, in the browser, for the page on screen only.
  useEffect(() => {
    let cancelled = false;
    for (const m of shown) {
      if (details[key(m)]) continue;
      forgeLookups(() => (cancelled ? Promise.resolve(null) : getMR(m.project_id, m.mr_iid))).then(
        (d) => d && !cancelled && setDetails((p) => ({ ...p, [key(m)]: d })),
        () => !cancelled && setDetails((p) => ({ ...p, [key(m)]: "noaccess" })),
      );
    }
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shownKeys]);

  return (
    <Section
      title={
        <>
          {title} <span className="count">{mrs.length}</span>
        </>
      }
      intro={intro}
      label={title}
      aside={<Pager page={page} total={mrs.length} onPage={setPage} />}
    >
      {mrs.length === 0 ? (
        <p className="muted">{empty}</p>
      ) : (
        <>
          <ul className="mr-list">
            {shown.map((m) => {
              const d = details[key(m)];
              return (
                <li key={key(m)}>
                  <span>
                    <span className="muted iid">
                      {t.ref}
                      {m.mr_iid}
                    </span>{" "}
                    {d && d !== "noaccess" ? (
                      <a href={d.web_url} target="_blank" rel="noopener noreferrer">
                        {d.title}
                      </a>
                    ) : (
                      <span className="muted">{d === "noaccess" ? `You can't open this one on ${t.name}` : "Loading…"}</span>
                    )}
                  </span>
                  <span className="muted small">{note(m)}</span>
                </li>
              );
            })}
          </ul>
        </>
      )}
    </Section>
  );
}
