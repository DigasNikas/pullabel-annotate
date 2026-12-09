import { expect, test } from "vitest";
import { limiter } from "./limit";

test("limiter runs at most n tasks at once, in order, and passes results and errors through", async () => {
  const run = limiter(2);
  let active = 0;
  let peak = 0;
  const started: number[] = [];
  const task =
    (i: number, fail = false) =>
    async () => {
      started.push(i);
      active++;
      peak = Math.max(peak, active);
      await new Promise((r) => setTimeout(r, 5));
      active--;
      if (fail) throw new Error(`no ${i}`);
      return i * 10;
    };
  const results = await Promise.allSettled([run(task(1)), run(task(2)), run(task(3, true)), run(task(4)), run(task(5))]);
  expect(peak).toBe(2);
  expect(started).toEqual([1, 2, 3, 4, 5]);
  expect(results.map((r) => (r.status === "fulfilled" ? r.value : (r.reason as Error).message))).toEqual([10, 20, "no 3", 40, 50]);
});
