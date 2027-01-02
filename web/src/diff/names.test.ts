import { expect, test } from "vitest";
import { shortNames } from "./names";

test("a file goes by its name, with the folders it takes to tell it from others", () => {
  expect(shortNames(["cmd/main.go", "pkg/pr/create.go"])).toEqual(["main.go", "create.go"]);
  expect(shortNames(["cmd/pr/main_test.go", "cmd/issue/main_test.go", "go.mod"])).toEqual([
    "pr/main_test.go",
    "issue/main_test.go",
    "go.mod",
  ]);
  expect(shortNames(["a/x/index.ts", "b/x/index.ts", "b/y/index.ts"])).toEqual(["a/x/index.ts", "b/x/index.ts", "y/index.ts"]);
  // One is the end of the other.
  expect(shortNames(["main.go", "cmd/main.go"])).toEqual(["main.go", "cmd/main.go"]);
  expect(shortNames([])).toEqual([]);
});
