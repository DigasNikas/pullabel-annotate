import { expect, test } from "vitest";
import { shortcutFor } from "./keys";

test("shortcutFor maps the first nine keys to 1-9", () => {
  expect(shortcutFor(0)).toBe("1");
  expect(shortcutFor(8)).toBe("9");
  expect(shortcutFor(9)).toBeNull();
  expect(shortcutFor(-1)).toBeNull();
});
