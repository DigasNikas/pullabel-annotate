import { expect, test } from "vitest";
import { sampleAll, sampleRandom } from "./sampling";

function seeded(seed: number) {
  return () => {
    seed = (seed * 1664525 + 1013904223) % 2 ** 32;
    return seed / 2 ** 32;
  };
}

test("sampleAll returns a copy of everything", () => {
  const xs = [1, 2, 3];
  const out = sampleAll(xs);
  expect(out).toEqual([1, 2, 3]);
  expect(out).not.toBe(xs);
});

test("sampleRandom is deterministic with a seeded rand", () => {
  const xs = Array.from({ length: 50 }, (_, i) => i);
  expect(sampleRandom(xs, 10, seeded(1))).toEqual(sampleRandom(xs, 10, seeded(1)));
  expect(sampleRandom(xs, 10, seeded(1))).not.toEqual(sampleRandom(xs, 10, seeded(2)));
});

test("sampleRandom returns min(n, len) distinct items from the input", () => {
  const xs = Array.from({ length: 50 }, (_, i) => i);
  const out = sampleRandom(xs, 10, seeded(3));
  expect(out).toHaveLength(10);
  expect(new Set(out).size).toBe(10);
  for (const x of out) expect(xs).toContain(x);
  expect(sampleRandom(xs, 80)).toHaveLength(50);
  expect(sampleRandom(xs, 0)).toEqual([]);
  expect(xs).toEqual(Array.from({ length: 50 }, (_, i) => i)); // input untouched
});
