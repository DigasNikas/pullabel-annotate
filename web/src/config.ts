import { api } from "./api";

// client_id is empty when only token sign-in is configured.
export type Config = { forge: "gitlab"; forge_url: string; client_id: string; token_login: boolean };

let cached: Promise<Config> | undefined;

export function getConfig(): Promise<Config> {
  cached ??= api.get<Config>("/api/config");
  return cached;
}
