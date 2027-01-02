import { hiddenNames } from "./RaterView";
import { Section } from "./Section";
import { api, type HistoryEntry, type Member } from "../api";
import { dayBefore, dayText, timeText } from "../dates";
import { getProject, getUser } from "../forge";
import { useLoad } from "../hooks";
import { useTerms, type Terms } from "../terms";

// History tells the dataset's story: who created it, changed its labels,
// projects and raters, and added MRs, and how those MRs were found. The
// server stores IDs; names are looked up on the forge here, in the browser.
export function History({ datasetId }: { datasetId: string }) {
  const t = useTerms();
  const loaded = useLoad(async () => {
    const got = await api.get<HistoryEntry[]>(`/api/datasets/${datasetId}/history`);
    return Array.isArray(got) ? got : [];
  }, [datasetId]);
  const entries = loaded.data ?? null;
  const error = loaded.error;
  // The server keeps IDs; names come from the forge.
  const names = useLoad(async () => {
    const h = entries ?? [];
    const projectIds = new Set<number>();
    const userIds = new Set<string>();
    for (const e of h) {
      for (const id of [...num(e.detail.project_ids), ...num(e.detail.added), ...num(e.detail.removed)]) projectIds.add(id);
      for (const m of [...members(e.detail.raters), ...members(e.detail.added), ...members(e.detail.removed)])
        if (m.kind === "user") userIds.add(m.ref);
    }
    const n: Names = { projects: {}, users: {} };
    await Promise.all([
      ...[...projectIds].map((id) =>
        getProject(id).then(
          (p) => (n.projects[id] = p.path_with_namespace),
          () => {},
        ),
      ),
      ...[...userIds].map((id) =>
        getUser(Number(id)).then(
          (u) => (n.users[id] = `@${u.username}`),
          () => {},
        ),
      ),
    ]);
    return n;
  }, [entries]).data ?? { projects: {}, users: {} };

  return (
    <Section title="History" intro="Who changed what, newest first. Only owners and admins see it.">
      {error && <p className="error">{error}</p>}
      {!entries && !error && <p className="muted">Loading…</p>}
      {entries && entries.length === 0 && <p className="muted">No changes recorded yet.</p>}
      {entries && entries.length > 0 && (
        <ol className="history-list">
          {entries.map((e, i) => {
            const [what, more] = describe(e, names, t);
            return (
              <li key={i}>
                <time dateTime={e.at} className="muted">
                  {timeText(e.at)}
                </time>
                <span className="muted">{e.by.username}</span>
                <span>
                  {what}
                  {more && <span className="muted block">{more}</span>}
                </span>
              </li>
            );
          })}
        </ol>
      )}
    </Section>
  );
}

type Names = { projects: Record<number, string>; users: Record<string, string> };

const num = (v: unknown): number[] => (Array.isArray(v) ? v.filter((x): x is number => typeof x === "number") : []);
const members = (v: unknown): Member[] =>
  Array.isArray(v) ? v.filter((x): x is Member => typeof x === "object" && x !== null && "kind" in x && "ref" in x) : [];
const str = (v: unknown) => (typeof v === "string" ? v : "");

// list joins names the way people write them: "a", "a and b", "a, b and c".
function list(xs: string[]): string {
  if (xs.length <= 1) return xs.join("");
  return `${xs.slice(0, -1).join(", ")} and ${xs[xs.length - 1]}`;
}

// describe returns what happened and, for added MRs, how they were found.
function describe(e: HistoryEntry, names: Names, t: Terms): [string, string?] {
  const d = e.detail;
  const project = (id: number) => names.projects[id] ?? `${t.project} #${id}`;
  const member = (m: Member) => (m.kind === "group" ? m.ref : (names.users[m.ref] ?? `user #${m.ref}`));
  switch (e.kind) {
    case "created": {
      const labels = Array.isArray(d.labels) ? d.labels.map(String) : [];
      return [`Created the dataset with the label${labels.length === 1 ? "" : "s"} ${list(labels)}`];
    }
    case "renamed":
      return [`Renamed it from ${str(d.from)} to ${str(d.to)}`];
    case "view_changed": {
      const hidden = Array.isArray(d.hidden) ? d.hidden.map(String) : [];
      return [hidden.length ? `Hid from raters: ${hiddenNames(hidden, t.name)}` : "Showed raters everything"];
    }
    case "projects_changed":
      return [
        [
          num(d.added).length > 0 && `Added ${list(num(d.added).map(project))} to the ${t.projects}`,
          num(d.removed).length > 0 && `Removed ${list(num(d.removed).map(project))} from the ${t.projects}`,
        ]
          .filter(Boolean)
          .join("; "),
      ];
    case "raters_changed": {
      const added = members(d.added).map(member);
      const removed = members(d.removed).map(member);
      return [
        [
          added.length > 0 && `Added ${list(added)} as ${added.length === 1 ? "a rater" : "raters"}`,
          removed.length > 0 && `Removed ${list(removed)}`,
        ]
          .filter(Boolean)
          .join("; "),
      ];
    }
    case "label_added":
      return [`Added the label ${str(d.key)}`];
    case "label_retired":
      return [`Retired the label ${str(d.key)}`];
    case "label_restored":
      return [`Restored the label ${str(d.key)}`];
    case "label_deleted":
      return [`Deleted the label ${str(d.key)}`];
    case "mrs_added": {
      const added = Number(d.added ?? 0);
      const already = Number(d.already_in_dataset ?? 0);
      const what = `Added ${added} ${added === 1 ? t.one : t.short}${already ? ` (${already} ${already === 1 ? "was" : "were"} already in the dataset)` : ""}`;
      const how: string[] = [];
      if (num(d.project_ids).length) how.push(`from ${list(num(d.project_ids).map(project))}`);
      // The record's second date is the first day the search left out.
      const from = str(d.merged_after);
      const until = d.merged_before ? dayBefore(str(d.merged_before)) : "";
      if (from && from === until) how.push(`merged on ${dayText(from)}`);
      else if (from && until) how.push(`merged from ${dayText(from)} to ${dayText(until)}`);
      else if (from) how.push(`merged from ${dayText(from)}`);
      else if (until) how.push(`merged until ${dayText(until)}`);
      // Newer entries say only that a branch was picked; older ones named it.
      if (d.target_branch_filter === true) how.push("one target branch");
      else if (str(d.target_branch)) how.push(`target branch ${str(d.target_branch)}`);
      if (d.filters && typeof d.filters === "object") how.push(narrowed(d.filters as Record<string, unknown>));
      if (d.sampling === "random") how.push(`random sample of ${d.requested} out of ${d.found} found`);
      if (d.sampling === "all" && d.found !== undefined) how.push(`all ${d.found} found`);
      if (d.sampling === "manual") how.push(d.found !== undefined ? `picked by hand out of ${d.found} found` : "picked by hand");
      if (Number(d.without_sha ?? 0) > 0) how.push(`${d.without_sha} without a commit left out`);
      if (d.parts !== undefined) how.push(`part ${d.part} of ${d.parts}`);
      return [what, how.length ? `Search: ${how.join(", ")}` : undefined];
    }
    default:
      return [e.kind];
  }
}

// narrowed describes the filters that narrowed a search, as recorded:
// choices and numbers, never the title words or author names.
function narrowed(f: Record<string, unknown>): string {
  const parts: string[] = [];
  if (f.title === "exclude") parts.push("titles filtered out by words");
  if (f.title === "include") parts.push("titles picked by words");
  const out = Number(f.authors_left_out ?? 0);
  if (out > 0) parts.push(`${out} ${out === 1 ? "author" : "authors"} left out`);
  if (f.description) parts.push("with a description");
  if (f.min_comments !== undefined) parts.push(`at least ${f.min_comments} ${Number(f.min_comments) === 1 ? "comment" : "comments"}`);
  const min = f.min_files;
  const max = f.max_files;
  if (min !== undefined && max !== undefined) parts.push(`${min} to ${max} files changed`);
  else if (min !== undefined) parts.push(`at least ${min} files changed`);
  else if (max !== undefined) parts.push(`at most ${max} files changed`);
  return `narrowed to ${f.matched ?? "?"}${parts.length ? `: ${parts.join(", ")}` : ""}`;
}
