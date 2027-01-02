import type { Config } from "./config";

// testConfig is a forge's configuration: GitLab, with sign-in through its app,
// unless the test says otherwise.
export const testConfig = (over: Partial<Config> = {}): Config => ({
  id: "f1",
  slug: "acme",
  name: "Acme GitLab",
  forge: "gitlab",
  forge_url: "https://gitlab.example.com",
  client_id: "c",
  token_login: false,
  ...over,
});

// serveUnder puts the page at a base path, as the server does: "/acme" for a
// forge's page. Without it, a test's page is at the root. command is how the
// server's commands are started, which the page has while there's no forge.
export function serveUnder(base: string, command = "pullabel-annotate") {
  const meta = (name: string, content: string) => Object.assign(document.createElement("meta"), { name, content });
  document.head.replaceChildren(meta("pullabel-base", base), meta("pullabel-command", command));
}
