// The browser's forge client. Pages call these; they go to the client for the
// forge this server is set up for. Data goes straight from the forge to this
// page with the rater's own token and is never sent to the Pullabel server.
import { getConfig } from "../config";
import * as gitea from "./gitea";
import * as github from "./github";
import * as gitlab from "./gitlab";
import type { SearchOptions } from "./paging";
import type { Commit, Discussion, FileDiff, GroupRef, MergedMR, MRFilter, ProjectRef, UserRef } from "./types";

export * from "./types";

export type ForgeClient = {
  getProject(id: number | string): Promise<ProjectRef & { default_branch?: string | null }>;
  listMyProjects(search: string): Promise<ProjectRef[]>;
  listMyGroups(search: string): Promise<GroupRef[]>;
  // everyone: read a long list whole, where a picker would do with its start.
  listMembers(source: { kind: "project" | "group"; ref: string }, query: string, o?: { everyone?: boolean }): Promise<UserRef[]>;
  searchUsers(query: string): Promise<UserRef[]>;
  getUser(id: number): Promise<{ id: number; username: string }>;
  listMergedMRs(projectId: number, f: MRFilter, o?: SearchOptions): Promise<MergedMR[]>;
  getMR(projectId: number, iid: number): Promise<MergedMR>;
  getMRDiffs(projectId: number, iid: number): Promise<FileDiff[]>;
  getRawFile(projectId: number, path: string, ref: string): Promise<string>;
  getMRCommits(projectId: number, iid: number): Promise<Commit[]>;
  getMRDiscussions(projectId: number, iid: number): Promise<Discussion[]>;
};

// Forgejo is a fork of Gitea and kept its API; the client tells them apart
// where they differ.
const clients: Record<string, ForgeClient> = { gitlab, github, gitea, forgejo: gitea };

async function client(): Promise<ForgeClient> {
  const { forge } = await getConfig();
  const c = clients[forge];
  if (!c) throw new Error(`This app doesn't support the forge "${forge}"`);
  return c;
}

export const getProject: ForgeClient["getProject"] = async (id) => (await client()).getProject(id);
export const listMyProjects: ForgeClient["listMyProjects"] = async (q) => (await client()).listMyProjects(q);
export const listMyGroups: ForgeClient["listMyGroups"] = async (q) => (await client()).listMyGroups(q);
export const listMembers: ForgeClient["listMembers"] = async (s, q, o) => (await client()).listMembers(s, q, o);
export const searchUsers: ForgeClient["searchUsers"] = async (q) => (await client()).searchUsers(q);
export const getUser: ForgeClient["getUser"] = async (id) => (await client()).getUser(id);
export const listMergedMRs: ForgeClient["listMergedMRs"] = async (p, f, o) => (await client()).listMergedMRs(p, f, o);
export const getMR: ForgeClient["getMR"] = async (p, i) => (await client()).getMR(p, i);
export const getMRDiffs: ForgeClient["getMRDiffs"] = async (p, i) => (await client()).getMRDiffs(p, i);
export const getRawFile: ForgeClient["getRawFile"] = async (p, path, ref) => (await client()).getRawFile(p, path, ref);
export const getMRCommits: ForgeClient["getMRCommits"] = async (p, i) => (await client()).getMRCommits(p, i);
export const getMRDiscussions: ForgeClient["getMRDiscussions"] = async (p, i) => (await client()).getMRDiscussions(p, i);
