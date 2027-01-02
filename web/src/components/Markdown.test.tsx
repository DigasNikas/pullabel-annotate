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

// HTML, which bots and templates use. Dependabot's commit list, for one, is
// nothing else, and used to be missing.
test("HTML reads as it does on the forge", () => {
  const { container } = show(
    [
      "<!-- Describe your change -->",
      "Bumps x from 1 to 2.",
      "",
      "<details>",
      "<summary>Commits</summary>",
      "<ul>",
      '<li><a href="https://github.com/x/x/commit/abc"><code>abc</code></a> Fix the lock, see #7</li>',
      "</ul>",
      "</details>",
      "",
      "Press <kbd>Enter</kbd><br>twice",
    ].join("\n"),
  );
  const details = container.querySelector("details")!;
  expect(details.open).toBe(false);
  expect(details.querySelector("summary")!.textContent).toBe("Commits");
  expect(details.querySelector("li")!.textContent).toBe("abc Fix the lock, see #7");
  expect(container.querySelector<HTMLAnchorElement>("li a")!.target).toBe("_blank");
  expect(container.querySelector('a[href="https://github.com/acme/api/issues/7"]')).toBeTruthy();
  expect(container.querySelector("kbd")!.textContent).toBe("Enter");
  expect(container.textContent).not.toContain("Describe your change");
});

test("Markdown inside <details> is still Markdown", () => {
  const { container } = show("<details><summary>Notes</summary>\n\n- **one** by @octo\n\n</details>\n\nafter");
  const details = container.querySelector("details")!;
  expect(details.querySelector("li strong")!.textContent).toBe("one");
  expect(details.querySelector("li a")!.getAttribute("href")).toBe("https://github.com/octo");
  expect(details.textContent).not.toContain("after");
});

test("HTML can't run anything, load anything or restyle the page", () => {
  const { container } = show(
    [
      '<p id="root" class="app" style="position:fixed" onclick="alert(1)" accesskey="1">hi</p>',
      '<a href="javascript:alert(1)">click</a>',
      "<script>alert(1)</script><style>body { display: none }</style>",
      '<iframe src="https://evil.example"></iframe><object data="x"></object><embed src="x">',
      '<form action="https://evil.example"><input name="password"><button>Sign in</button></form>',
      '<picture><source srcset="https://evil.example/1.png"><img src="https://evil.example/2.png" onerror="alert(1)"></picture>',
      '<svg onload="alert(1)"><image href="https://evil.example/3.png"/></svg>',
      '<video src="https://evil.example/4.mp4" autoplay></video><audio src="x"></audio>',
      '<link rel="stylesheet" href="https://evil.example/5.css"><meta http-equiv="refresh" content="0"><base href="https://evil.example">',
    ].join("\n\n"),
  );
  const gone = "script, style, iframe, object, embed, form, button, img, picture, source, svg, image, video, audio, link, meta, base";
  expect(container.querySelector(gone)).toBeNull();
  expect(container.textContent).not.toContain("display: none");
  expect(container.textContent).toContain("hi");
  for (const el of container.querySelectorAll(".markdown *")) {
    for (const { name } of el.attributes) expect(name).not.toMatch(/^(on|style$|id$|class$|name$|accesskey$|src|action$)/);
    expect(el.getAttribute("href") ?? "").not.toMatch(/^javascript:/);
  }
});

// Pictures in private projects can't load here, and loading others would
// tell their hosts who's reading. They're links, named as well as we can.
test("pictures are links with their description, or their file's name", () => {
  const { container } = show(
    '![The new page](https://x.example/a.png) <img width="90" src="https://x.example/logo.svg"> <img src="https://github.com/user-attachments/assets/1b2c">',
  );
  expect(href("The new page")).toBe("https://x.example/a.png");
  expect(href("logo.svg")).toBe("https://x.example/logo.svg");
  expect(href("image")).toBe("https://github.com/user-attachments/assets/1b2c");
  expect(container.querySelector("img")).toBeNull();
});

test("a picture that links somewhere is that link", () => {
  const { container } = show("[![Build passing](https://x.example/badge.svg)](https://ci.example/1)");
  expect(screen.getAllByRole("link")).toHaveLength(1);
  expect(href("Build passing")).toBe("https://ci.example/1");
  expect(container.querySelector("a a")).toBeNull();
});

test("GitLab: a picture's size isn't text", () => {
  const { container } = show("![image](/uploads/1f/image.png){width=900 height=83}\n\nand {width=1} here", "gitlab");
  expect(href("image")).toBe("https://gitlab.example.com/acme/api/uploads/1f/image.png");
  expect(container.textContent).not.toContain("{width=900");
  expect(container.textContent).toContain("and {width=1} here");
});

test(":tada: shows as its emoji, but not in code", async () => {
  const { container } = show("Done :tada: at 10:30:45, :no_such_thing: and `:tada:`");
  expect(await screen.findByText(/🎉/)).toBeTruthy();
  expect(container.textContent).toBe("Done 🎉 at 10:30:45, :no_such_thing: and :tada:");
});

// On GitHub, Gitea and Forgejo a new line in a description is one; GitLab
// wants an empty line, as plain Markdown does.
test("a new line breaks the line where the forge says so", () => {
  expect(show("Fixes #1\nDepends on #2", "github").container.querySelectorAll("br")).toHaveLength(1);
  cleanup();
  expect(show("one\ntwo", "gitea").container.querySelectorAll("br")).toHaveLength(1);
  cleanup();
  expect(show("one\ntwo", "gitlab").container.querySelectorAll("br")).toHaveLength(0);
  cleanup();
  // Within HTML it's only a space, on every forge.
  expect(show("<p>one\ntwo</p>", "github").container.querySelectorAll("br")).toHaveLength(0);
});

test("a footnote stays on the page", () => {
  const { container } = show("See[^1].\n\n[^1]: The note.");
  const ref = container.querySelector<HTMLAnchorElement>("sup a")!;
  expect(ref.target).toBe("");
  expect(container.querySelector(ref.getAttribute("href")!)!.textContent).toContain("The note.");
});
