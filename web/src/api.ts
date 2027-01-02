// Client for the Pullabel server API. MR content never goes through here.
import { base } from "./base";

export class Unauthenticated extends Error {
  constructor() {
    super("not signed in");
  }
}

// What pages say for errors people can do something about.
const sentences: Record<string, string> = {
  forge_changed: "There's another forge at this address now. Reload the page to sign in to it.",
  not_found: "There's no such dataset, or you don't have access to it.",
};

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
  ) {
    super(sentences[code] ?? `${status} ${code}`);
  }
}

let onUnauthenticated: () => void = () => {};

// The signed-in shell registers this so an expired session sends the user through sign-in.
export function setUnauthenticatedHandler(fn: () => void) {
  onUnauthenticated = fn;
}

let forge = "";

// setForge says which forge this page is for, by its ID. Requests name it from
// then on, and the server refuses those meant for another: a page left open
// while its forge was replaced still has that one's tokens.
export function setForge(id: string) {
  forge = id;
}

async function request<T>(method: string, path: string, body?: unknown, under = base()): Promise<T> {
  const headers: Record<string, string> = {};
  if (method !== "GET") headers["Content-Type"] = "application/json";
  if (forge) headers["Pullabel-Forge"] = forge;
  const res = await fetch(under + path, {
    method,
    headers,
    credentials: "same-origin",
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (res.status === 401) {
    if (path !== "/api/session") onUnauthenticated();
    throw new Unauthenticated();
  }
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw new ApiError(res.status, err.error ?? "unknown");
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

export const api = {
  get: <T>(path: string) => request<T>("GET", path),
  send: <T = void>(method: "POST" | "PUT" | "PATCH" | "DELETE", path: string, body?: unknown) => request<T>(method, path, body),
};

// One of the server's forges, as the page to choose one shows it.
export type ForgeEntry = { slug: string; name: string; kind: string; host: string };

// listForges gives the server's forges. The list is at the root, for no forge
// in particular.
export const listForges = () => request<ForgeEntry[]>("GET", "/api/forges", undefined, "");

// Shapes from the API contract.
export type User = { id: number; username: string; admin: boolean };
export type Role = "owner" | "rater" | "admin";
// raters: people who have labeled at least one MR in the dataset.
// mine are the MRs you've labeled, left the ones you've neither labeled nor
// skipped, and raters the people who've labeled any.
export type Progress = { items: number; mine: number; raters: number; left: number };
export type Member = { kind: "group" | "user"; ref: string };
// The parts of an MR a dataset can hide from its raters, in display order.
export const PARTS = ["title", "author", "description", "changes", "commits", "discussions", "forge_links"] as const;
export type Part = (typeof PARTS)[number];
export type Dataset = {
  id: string;
  name: string;
  source_project_ids: number[];
  owner_id: number;
  keys: { key: string; retired: boolean }[];
  members: Member[];
  role: Role;
  can_manage: boolean;
  can_rate: boolean;
  // Managers export; one who also rates only once they've finished.
  can_export: boolean;
  // What raters don't see while labeling.
  hidden: Part[];
  progress: Progress;
};
export type DatasetSummary = {
  id: string;
  name: string;
  role: Role;
  can_manage: boolean;
  can_rate: boolean;
  can_export: boolean;
  progress: Progress;
};
export type ItemRef = {
  project_id: number;
  mr_iid: number;
  merge_sha: string;
  head_sha: string;
  base_sha?: string; // absent when the forge's search didn't give it
  sampled_by?: "all" | "random" | "manual";
};

// One entry in a dataset's history. detail depends on kind; see History.tsx.
export type HistoryEntry = {
  at: string;
  by: { id: number; username: string };
  kind: string;
  detail: Record<string, unknown>;
};

// One of your own answers in a dataset: a label, or a skip.
export type Answer = {
  project_id: number;
  mr_iid: number;
  merge_sha: string;
  label: string | null;
  skipped: boolean;
  at: string;
};

// How far labeling has got, for a dataset's owner: counts, never answers.
export type MRProgress = {
  project_id: number;
  mr_iid: number;
  merge_sha: string;
  labels: number;
  skips: number;
  no_access: number;
};
export type ProgressReport = {
  items: number;
  raters: { rater_id: number; labeled: number; skipped: number }[];
  mrs: MRProgress[];
};
