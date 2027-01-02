import { expect, test } from "vitest";
import { commitURL, projectName, projectURL } from "./types";

test("project and commit addresses on GitLab, GitHub, Gitea and Forgejo", () => {
  expect(projectURL("https://gitlab.example.com/acme/api/-/merge_requests/7")).toBe("https://gitlab.example.com/acme/api");
  expect(commitURL("https://gitlab.example.com/acme/api/-/merge_requests/7", "abc")).toBe(
    "https://gitlab.example.com/acme/api/-/commit/abc",
  );
  expect(projectURL("https://github.com/acme/api/pull/7")).toBe("https://github.com/acme/api");
  expect(commitURL("https://github.com/acme/api/pull/7", "abc")).toBe("https://github.com/acme/api/commit/abc");
  expect(projectURL("https://codeberg.org/acme/api/pulls/7")).toBe("https://codeberg.org/acme/api");
  expect(commitURL("https://codeberg.org/acme/api/pulls/7", "abc")).toBe("https://codeberg.org/acme/api/commit/abc");
});

test("projectName is the project's path on its forge", () => {
  expect(projectName("https://gitlab.example.com/acme/tools/api/-/merge_requests/7")).toBe("acme/tools/api");
  expect(projectName("https://github.com/acme/api/pull/7")).toBe("acme/api");
  expect(projectName("https://codeberg.org/acme/api/pulls/7")).toBe("acme/api");
  expect(projectName("")).toBe("");
});
