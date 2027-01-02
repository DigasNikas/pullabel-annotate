// What every forge client returns, in the shapes the pages use. A forge's
// own vocabulary (projects or repositories, MRs or PRs) is mapped to these.

export class ForgeUnauthorized extends Error {
  constructor() {
    super("Your forge session expired");
  }
}

export class ForgeError extends Error {
  constructor(public status: number) {
    super(`The forge returned ${status}`);
  }
}

let onUnauthorized: () => void = () => {};

// The signed-in shell registers this to send the user back through sign-in.
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

export function unauthorized(): never {
  onUnauthorized();
  throw new ForgeUnauthorized();
}

export type MergedMR = {
  project_id: number;
  iid: number;
  title: string;
  author: { id: number; username: string };
  merged_at: string;
  web_url: string;
  merge_sha: string; // empty when the forge doesn't say
  head_sha: string; // the MR's last commit, which its diff shows; empty when the forge doesn't say
  changes_count: string | null;
  description?: string;
  // Comments people wrote (conversation and review), where the forge says;
  // the GitHub list doesn't, a single pull request does.
  comments?: number;
  base_sha?: string; // what its diff is taken against
};

export type ProjectRef = { id: number; path_with_namespace: string; web_url: string };
export type GroupRef = { id: number; full_path: string; web_url: string };
export type UserRef = { id: number; username: string; name: string };

export type MRFilter = { mergedAfter?: string; mergedBefore?: string; targetBranch?: string };

// One file's change in an MR, as GitLab reports it. diff is a unified diff
// without the file headers; too_large or collapsed mean GitLab left it out.
export type FileDiff = {
  old_path: string;
  new_path: string;
  diff: string;
  new_file?: boolean;
  renamed_file?: boolean;
  deleted_file?: boolean;
  too_large?: boolean;
  collapsed?: boolean;
  generated_file?: boolean;
};

export type Commit = { id: string; short_id: string; title: string; author_name: string; created_at: string; web_url: string };

export type Note = {
  id: number;
  body: string;
  author: { username: string };
  created_at: string;
  system: boolean;
  resolved?: boolean;
  position?: { new_path?: string; new_line?: number | null; old_path?: string; old_line?: number | null } | null;
};
export type Discussion = { id: string; notes: Note[] };

// projectURL turns a merge request's or pull request's address into its
// project's or repository's: GitLab's …/-/merge_requests/7, GitHub's
// …/pull/7, Gitea's and Forgejo's …/pulls/7.
export function projectURL(mrURL: string): string {
  return mrURL.replace(/\/-\/merge_requests\/\d+$/, "").replace(/\/pulls?\/\d+$/, "");
}

// projectName is the project's or repository's path on its forge, acme/api,
// from the address of one of its merge requests.
export function projectName(mrURL: string): string {
  return projectURL(mrURL).replace(/^https?:\/\/[^/]+\//, "");
}

// commitURL is where a commit of that project shows on the forge.
export function commitURL(mrURL: string, sha: string): string {
  const project = projectURL(mrURL);
  return /\/-\/merge_requests\/\d+$/.test(mrURL) ? `${project}/-/commit/${sha}` : `${project}/commit/${sha}`;
}
