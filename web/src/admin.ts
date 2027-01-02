// The part of the Pullabel API that manages the server's forges, for whoever
// runs it. It's at the root, and has a session of its own.
import { api, ApiError, Unauthenticated } from "./api";
import { command } from "./base";
import type { Config } from "./config";

export type Kind = Config["forge"];

// A forge as whoever runs the server set it up. address is where people open it.
export type AdminForge = {
  slug: string;
  name: string;
  kind: Kind;
  url: string;
  client_id: string;
  token_login: boolean;
  allowed_groups: string[];
  admins: string[];
  address: string;
};

// What removing a forge deletes.
export type Counts = { datasets: number; answers: number; sessions: number };

// What a test of the connection found.
export type Check = { name: string; status: "ok" | "warn" | "fail" | "skip"; detail: string };

// How to make the app people sign in with, on their forge: where, and what to
// enter there.
export type AppSpec = {
  kind: Kind;
  no_app?: boolean;
  app?: string;
  page?: string;
  fields?: { name: string; value: string }[];
  note?: string;
};

const at = (slug: string) => `/api/admin/forges/${encodeURIComponent(slug)}`;

export const admin = {
  open: (token: string) => api.send("POST", "/api/admin/session", { token }),
  signOut: () => api.send("DELETE", "/api/admin/session"),
  forges: () => api.get<{ forges: AdminForge[] }>("/api/admin/forges").then((r) => r.forges),
  forge: (slug: string) => api.get<AdminForge & Counts>(at(slug)),
  add: (forge: Omit<AdminForge, "address">) => api.send<AdminForge>("POST", "/api/admin/forges", forge),
  // Only what's given changes. A forge's kind and url can't.
  edit: (slug: string, changes: Partial<Omit<AdminForge, "kind" | "url" | "address">>) => api.send<AdminForge>("PATCH", at(slug), changes),
  remove: (slug: string) => api.send("DELETE", at(slug)),
  signEveryoneOut: (slug: string) => api.send<{ sessions: number }>("DELETE", `${at(slug)}/sessions`),
  // These two are for a forge as it's being set up, stored or not.
  test: (forge: Pick<AdminForge, "kind" | "url" | "client_id">) =>
    api.send<{ checks: Check[] }>("POST", "/api/admin/test", forge).then((r) => r.checks),
  app: (forge: Pick<AdminForge, "kind" | "url">) => api.send<AppSpec>("POST", "/api/admin/app", forge),
};

// slugFrom suggests the address of a forge with this name. It's empty when the
// name has nothing an address can be made of, as in Cyrillic or Chinese.
export function slugFrom(name: string): string {
  return name
    .normalize("NFKD")
    .replace(/\p{M}/gu, "") // accents, apart from their letters by now
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-/, "")
    .slice(0, 40)
    .replace(/-$/, "");
}

// labels are what the form calls a forge's settings.
export function labels(kind: Kind) {
  return {
    kind: "Type",
    url: "Forge address",
    name: "Name",
    slug: "Address",
    client_id: kind === "gitlab" ? "Application ID" : "Client ID",
    token_login: "Let people sign in with a read-only personal access token",
    allowed_groups: "Who can sign in",
    admins: "Admins",
  };
}

// inWords puts the form's labels in a message from the server, which names
// settings by the command's options, and the address as slug at the start.
export function inWords(message: string, kind: Kind): string {
  const words: Record<string, string> = labels(kind);
  return message.replace(/(^|\s)--([a-z-]+)|^slug\b/g, (found, space = "", option = "slug") => {
    const label = words[option.replaceAll("-", "_")];
    return label ? `${space}“${label}”` : found;
  });
}

// explain is what the admin page says for an error. The server answers with
// sentences here, for all but its own trouble.
export function explain(error: unknown, kind: Kind = "gitlab"): string {
  if (error instanceof Unauthenticated)
    return `Your sign-in has ended. Make a new link with “${command()} admin”, open it in another tab, then try again here.`;
  if (!(error instanceof ApiError)) return error instanceof Error ? error.message : String(error);
  if (error.code === "internal") return "Something went wrong on the server. Its log says what.";
  return error.code.includes(" ") ? inWords(error.code, kind) : error.message;
}
