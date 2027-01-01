import { expect, test } from "vitest";
import { base } from "./base";
import { serveUnder } from "./test-helpers";

test("the base is what the server wrote into the page", () => {
  serveUnder("/acme");
  expect(base()).toBe("/acme");
  serveUnder("");
  expect(base()).toBe("");
});
