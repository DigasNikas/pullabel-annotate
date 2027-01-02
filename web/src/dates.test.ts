import { afterEach, expect, test, vi } from "vitest";
import { dateText, dayAfter, dayBefore, dayText } from "./dates";

afterEach(() => vi.unstubAllEnvs());

test("the day before and after, across months and years", () => {
  expect(dayAfter("2026-02-28")).toBe("2026-03-01");
  expect(dayAfter("2025-12-31")).toBe("2026-01-01");
  expect(dayBefore("2024-03-01")).toBe("2024-02-29");
});

test("a day reads the same in every time zone; a moment is local", () => {
  for (const tz of ["America/Los_Angeles", "Pacific/Auckland", "UTC"]) {
    vi.stubEnv("TZ", tz);
    expect(dayText("2021-09-16")).toMatch(/16/);
  }
  vi.stubEnv("TZ", "Pacific/Auckland");
  expect(dateText("2021-09-16T20:00:00Z")).toMatch(/17/);
  vi.stubEnv("TZ", "America/Los_Angeles");
  expect(dateText("2021-09-16T20:00:00Z")).toMatch(/16/);
});
