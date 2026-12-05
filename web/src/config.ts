import { api } from "./api";

export type Config = { forge: "gitlab"; forge_url: string; client_id: string };

let cached: Promise<Config> | undefined;

export function getConfig(): Promise<Config> {
  cached ??= api.get<Config>("/api/config");
  return cached;
}
