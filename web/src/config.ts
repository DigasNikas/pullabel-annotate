import { api } from "./api";

// client_id is empty when only token sign-in is configured.
// api_url is where the forge's REST API lives (api.github.com on GitHub.com).
export type Config = {
  forge: "gitlab" | "github" | "gitea" | "forgejo";
  forge_url: string;
  api_url?: string;
  client_id: string;
  token_login: boolean;
};

let cached: Promise<Config> | undefined;

export function getConfig(): Promise<Config> {
  cached ??= api.get<Config>("/api/config");
  return cached;
}
