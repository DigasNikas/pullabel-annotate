import type { MergedMR } from "./forge";

// Filters that narrow the MRs a search found, before sampling: by title, by
// author, to ones with a description, with comments, or of a size. Inputs
// stay as typed (strings for the size boxes), so the form can hold them.
export type MRFilters = {
  title: { mode: "include" | "exclude"; text: string };
  leftOutAuthors: number[]; // author IDs
  description: boolean;
  comments: { on: boolean; min: number };
  files: { min: string; max: string }; // empty: no bound
};

export const noFilters: MRFilters = {
  title: { mode: "exclude", text: "" },
  leftOutAuthors: [],
  description: false,
  comments: { on: false, min: 1 },
  files: { min: "", max: "" },
};

// titleTerms are the comma-separated words, trimmed and lower-cased.
const titleTerms = (text: string) =>
  text
    .split(",")
    .map((w) => w.trim().toLowerCase())
    .filter(Boolean);

// A word finds the MRs with it in their title, and a number also the MR with
// that number: "!4721", "#4721" or just "4721".
const titleHas = (m: MergedMR, word: string) => m.title.toLowerCase().includes(word) || word.replace(/^[!#]/, "") === String(m.iid);

const bound = (s: string) => (s.trim() === "" ? undefined : Number(s));

// fileCount reads changes_count, which GitLab can give as "1000+".
const fileCount = (m: MergedMR) => (m.changes_count === null ? undefined : parseInt(m.changes_count, 10));

const sizeOn = (f: MRFilters) => bound(f.files.min) !== undefined || bound(f.files.max) !== undefined;

export function hasFilters(f: MRFilters): boolean {
  return titleTerms(f.title.text).length > 0 || f.leftOutAuthors.length > 0 || f.description || f.comments.on || sizeOn(f);
}

// applyFilters keeps the MRs that match every filter. unknown counts those
// left out only because the forge didn't say a count a filter needs.
export function applyFilters(mrs: MergedMR[], f: MRFilters): { kept: MergedMR[]; unknown: number } {
  const terms = titleTerms(f.title.text);
  const out = new Set(f.leftOutAuthors);
  const min = bound(f.files.min);
  const max = bound(f.files.max);
  let unknown = 0;
  const kept = mrs.filter((m) => {
    if (terms.length) {
      const hit = terms.some((w) => titleHas(m, w));
      if (hit !== (f.title.mode === "include")) return false;
    }
    if (out.has(m.author.id)) return false;
    if (f.description && !(m.description ?? "").trim()) return false;
    let missing = false;
    if (f.comments.on) {
      if (m.comments === undefined) missing = true;
      else if (m.comments < f.comments.min) return false;
    }
    if (min !== undefined || max !== undefined) {
      const n = fileCount(m);
      if (n === undefined || Number.isNaN(n)) missing = true;
      else if ((min !== undefined && n < min) || (max !== undefined && n > max)) return false;
    }
    if (missing) unknown++;
    return !missing;
  });
  return { kept, unknown };
}

// needsDetails are the MRs a turned-on filter can't decide from what the
// search returned: they need fetching one by one.
export function needsDetails(mrs: MergedMR[], f: MRFilters): MergedMR[] {
  const size = sizeOn(f);
  return mrs.filter((m) => (f.comments.on && m.comments === undefined) || (size && m.changes_count === null));
}

// authorsOf lists the found MRs' authors, most MRs first.
export function authorsOf(mrs: MergedMR[]): { id: number; username: string; count: number }[] {
  const by = new Map<number, { id: number; username: string; count: number }>();
  for (const m of mrs) {
    const a = by.get(m.author.id) ?? { id: m.author.id, username: m.author.username, count: 0 };
    a.count++;
    by.set(m.author.id, a);
  }
  return [...by.values()].sort((a, b) => b.count - a.count || a.username.localeCompare(b.username));
}

// filtersSummary is what the dataset's history keeps of the filters: what
// was filtered on, never the title words or author names. Null without any.
export function filtersSummary(f: MRFilters, matched: number): Record<string, unknown> | null {
  if (!hasFilters(f)) return null;
  const min = bound(f.files.min);
  const max = bound(f.files.max);
  return {
    ...(titleTerms(f.title.text).length > 0 && { title: f.title.mode }),
    ...(f.leftOutAuthors.length > 0 && { authors_left_out: f.leftOutAuthors.length }),
    ...(f.description && { description: true }),
    ...(f.comments.on && { min_comments: f.comments.min }),
    ...(min !== undefined && { min_files: min }),
    ...(max !== undefined && { max_files: max }),
    matched,
  };
}
