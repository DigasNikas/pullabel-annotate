import { api, setForge } from "./api";

// The forge this page is for. Its id is its own for good: another forge can
// get its slug and name after it's gone, and never its id.
// client_id is empty when only token sign-in is configured.
// api_url is where the forge's REST API lives (api.github.com on GitHub.com).
export type Config = {
  id: string;
  slug: string;
  name: string;
  forge: "gitlab" | "github" | "gitea" | "forgejo";
  forge_url: string;
  api_url?: string;
  client_id: string;
  token_login: boolean;
};

let cached: Promise<Config> | undefined;

export function getConfig(): Promise<Config> {
  cached ??= api.get<Config>("/api/config").then((cfg) => {
    setForge(cfg.id);
    return cfg;
  });
  return cached;
}
