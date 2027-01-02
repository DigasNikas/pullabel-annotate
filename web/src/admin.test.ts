import { expect, test } from "vitest";
import cases from "../../internal/manage/testdata/forges.json?raw";
import { explain, inWords, slugFrom } from "./admin";
import { ApiError, Unauthenticated } from "./api";
import { serveUnder } from "./test-helpers";

test.each([
  ["GitLab (partners)", "gitlab-partners"],
  ["Développement", "developpement"],
  ["- R&D -", "r-d"],
  ["a".repeat(60), "a".repeat(40)],
  [`${"a".repeat(39)} b`, "a".repeat(39)], // cut at a dash
  ["Отдел", ""],
  ["内部", ""],
])("the address for a forge named %s is “%s”", (name, slug) => {
  expect(slugFrom(name)).toBe(slug);
});

test("the server's messages get the form's labels", () => {
  const neither = "--client-id or --token-login is required: an app to sign in with, or personal access tokens";
  const tokens = "“Let people sign in with a read-only personal access token”";
  expect(inWords(neither, "gitlab")).toMatch(`“Application ID” or ${tokens} is required: an app`);
  expect(inWords(neither, "github")).toMatch(`“Client ID” or ${tokens} is required: an app`);
  expect(inWords("slug must be 2 to 40 lowercase letters", "gitlab")).toBe("“Address” must be 2 to 40 lowercase letters");
  expect(inWords("answers, but not as gitea's API does: check --kind and --url", "gitea")).toBe(
    "answers, but not as gitea's API does: check “Type” and “Forge address”",
  );
});

// The command's tests and the API's refuse these forges too.
test("every option a message names has a label", () => {
  const refused = (JSON.parse(cases) as { refused?: string }[]).flatMap((c) => c.refused ?? []);
  const options = new Set(refused.join(" ").match(/--[a-z-]+/g));
  expect([...options].sort()).toEqual(["--admins", "--allowed-groups", "--client-id", "--kind", "--name", "--token-login", "--url"]);
  for (const why of refused) expect(inWords(why, "gitlab")).not.toMatch(/--[a-z]|^slug/);
});

test("what someone typed stays as it is in a message", () => {
  expect(inWords('there\'s already a forge "my--name"', "gitlab")).toBe('there\'s already a forge "my--name"');
});

test("an error says what to do about it", () => {
  serveUnder("", "npx pullabel-annotate");
  expect(explain(new ApiError(400, "--name is required"), "gitlab")).toBe("“Name” is required");
  expect(explain(new ApiError(500, "internal"), "gitlab")).toBe("Something went wrong on the server. Its log says what.");
  expect(explain(new Unauthenticated(), "gitlab")).toBe(
    "Your sign-in has ended. Make a new link with “npx pullabel-annotate admin”, open it in another tab, then try again here.",
  );
});
