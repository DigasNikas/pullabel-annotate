import { useContext } from "react";
import { SessionContext } from "./session";

// What the forge calls the changes being labeled. Titles use the long form;
// running text can use the short one, as people on that forge do.
export type Terms = { title: string; long: string; short: string };

const byForge: Record<string, Terms> = {
  gitlab: { title: "Merge requests", long: "merge requests", short: "MRs" },
  github: { title: "Pull requests", long: "pull requests", short: "PRs" },
};

export function terms(forge: string | undefined): Terms {
  return byForge[forge ?? ""] ?? byForge.gitlab;
}

// useTerms gives the terms for the forge this server is set up for.
export function useTerms(): Terms {
  return terms(useContext(SessionContext)?.cfg.forge);
}
