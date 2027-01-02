import { useContext } from "react";
import { SessionContext } from "./session";

// The forge's own words for what the app shows: its name, what it calls the
// changes being labeled (titles use the long form, running text the short
// one, as people on that forge do), how it writes their numbers, and what it
// calls projects and groups.
export type Terms = {
  name: string;
  title: string;
  long: string;
  longOne: string;
  short: string;
  one: string;
  ref: string;
  project: string;
  projects: string;
  Projects: string;
  group: string; // and a team is one inside another, acme/eng
  team: string;
  groups: string;
  yourGroups: string;
  rater: string; // who can be added as one
};

const byForge: Record<string, Terms> = {
  gitlab: {
    name: "GitLab",
    title: "Merge requests",
    long: "merge requests",
    longOne: "merge request",
    short: "MRs",
    one: "MR",
    ref: "!",
    project: "project",
    projects: "projects",
    Projects: "Projects",
    group: "group",
    team: "group",
    groups: "groups",
    yourGroups: "Your groups",
    rater: "a group or person",
  },
  github: {
    name: "GitHub",
    title: "Pull requests",
    long: "pull requests",
    longOne: "pull request",
    short: "PRs",
    one: "PR",
    ref: "#",
    project: "repository",
    projects: "repositories",
    Projects: "Repositories",
    group: "organization",
    team: "team",
    groups: "organizations and teams",
    yourGroups: "Your organizations and teams",
    rater: "an organization, team or person",
  },
};

// Gitea and Forgejo speak as GitHub does.
byForge.gitea = { ...byForge.github, name: "Gitea" };
byForge.forgejo = { ...byForge.github, name: "Forgejo" };

export function terms(forge: string | undefined): Terms {
  return byForge[forge ?? ""] ?? byForge.gitlab;
}

// useTerms gives the terms for the forge this server is set up for.
export function useTerms(): Terms {
  return terms(useContext(SessionContext)?.cfg.forge);
}
