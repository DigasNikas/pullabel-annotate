import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { SessionContext } from "../session";
import { testConfig } from "../test-helpers";
import { Markdown } from "./Markdown";

afterEach(cleanup);

const cfg = (forge: "gitlab" | "github" | "gitea", forge_url: string) => ({
  user: { id: 1, username: "me", admin: false },
  cfg: testConfig({ forge, forge_url }),
});

function show(text: string, forge: "gitlab" | "github" | "gitea" = "github") {
  const url = forge === "github" ? "https://github.com" : forge === "gitea" ? "https://gitea.example.com" : "https://gitlab.example.com";
  const base = forge === "gitlab" ? `${url}/acme/api` : `${url}/acme/api`;
  return render(
    <SessionContext.Provider value={cfg(forge, url)}>
      <Markdown text={text} base={base} />
    </SessionContext.Provider>,
  );
}

const href = (name: string) => screen.getByRole("link", { name }).getAttribute("href");

// References and mentions link where they do on the forge.
test("on GitHub, #12 and @octo link to the issue or pull request and the account", () => {
  show("Fixes #12, thanks @octo. Mail me at a@b.com.");
  expect(href("#12")).toBe("https://github.com/acme/api/issues/12");
  expect(href("@octo")).toBe("https://github.com/octo");
  expect(screen.queryByRole("link", { name: "@b.com" })).toBeNull();
});

test("on GitLab, !34 is a merge request and #12 an issue", () => {
  show("See !34 and #12 by @jdoe", "gitlab");
  expect(href("!34")).toBe("https://gitlab.example.com/acme/api/-/merge_requests/34");
  expect(href("#12")).toBe("https://gitlab.example.com/acme/api/-/issues/12");
  expect(href("@jdoe")).toBe("https://gitlab.example.com/jdoe");
});

test("on Gitea, #12 links to the issue", () => {
  show("Closes #12", "gitea");
  expect(href("#12")).toBe("https://gitea.example.com/acme/api/issues/12");
});

test("references in code, and in links already, stay as they are", () => {
  show("`#12` and [see #13](https://example.com/x)");
  expect(screen.queryByRole("link", { name: "#12" })).toBeNull();
  expect(href("see #13")).toBe("https://example.com/x");
  expect(screen.getAllByRole("link")).toHaveLength(1);
});

// GitHub's alerts: > [!NOTE], > [!WARNING]…
test("GitHub alerts render as titled callouts", () => {
  const { container } = show("> [!WARNING]\n> Run the migration first.");
  const alert = container.querySelector("blockquote.markdown-alert.warning")!;
  expect(alert).toBeTruthy();
  expect(alert.textContent).toContain("Warning");
  expect(alert.textContent).toContain("Run the migration first.");
  expect(alert.textContent).not.toContain("[!WARNING]");
});

test("a plain quote stays a quote", () => {
  const { container } = show("> just quoting");
  expect(container.querySelector("blockquote")!.className).toBe("");
});
