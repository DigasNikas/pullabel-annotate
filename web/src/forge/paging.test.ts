import { expect, test, vi } from "vitest";
import { readPages, toPage } from "./paging";

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

// A list as the forges send it: pages of any size, and a Link header that
// names the next page and, where the forge counts, the last.
function forge(sizes: number[], { last = true, header = true, slow = (_page: number): number => 1 } = {}) {
  const asked: number[] = [];
  let active = 0;
  const peak = { n: 0 };
  const read = async (page: number) => {
    asked.push(page);
    peak.n = Math.max(peak.n, ++active);
    await wait(slow(page));
    active--;
    const from = sizes.slice(0, page - 1).reduce((a, b) => a + b, 0);
    const items = Array.from({ length: sizes[page - 1] ?? 0 }, (_, i) => from + i);
    const links = [
      page < sizes.length && `<https://forge.example.com/api?page=${page + 1}&per_page=100>; rel="next"`,
      `<https://forge.example.com/api?page=1&per_page=100>; rel="first"`,
      last && `<https://forge.example.com/api?per_page=100&page=${sizes.length}>; rel="last"`,
    ].filter(Boolean);
    const headers: Record<string, string> = header ? { Link: links.join(", ") } : {};
    if (header && last) headers["X-Total"] = String(sizes.reduce((a, b) => a + b, 0));
    return toPage<number>(new Response(JSON.stringify(items), { headers }), (got) => got.length >= 100);
  };
  return { read, asked, peak };
}

const upTo = (n: number) => Array.from({ length: n }, (_, i) => i);

// GitLab cuts a page first and then leaves out what the reader can't see.
test("a short page in the middle doesn't end a list", async () => {
  const f = forge([60, 100, 0, 7]);
  expect(await readPages(f.read)).toEqual(upTo(167));
  expect(f.asked).toEqual([1, 2, 3, 4]);
});

test("pages after the first are read four at a time, and stay in order", async () => {
  const f = forge([100, 100, 100, 100, 100, 100, 100, 3], { slow: (page) => (page === 2 ? 20 : 2) });
  expect(await readPages(f.read)).toEqual(upTo(703));
  expect(f.peak.n).toBe(4);
});

// Past 10,000 entries GitLab stops counting, but still names the next page.
test("a list that doesn't say where it ends is read to its end", async () => {
  const f = forge([100, 90, 100, 100, 100, 100, 1], { last: false });
  expect(await readPages(f.read)).toEqual(upTo(591));
});

test("without a Link header, a page's length decides, one page at a time", async () => {
  const f = forge([100, 100, 30], { header: false });
  expect(await readPages(f.read)).toEqual(upTo(230));
  expect(f.asked).toEqual([1, 2, 3]);
  expect(f.peak.n).toBe(1);
});

test("a list grown by a page meanwhile is still read to its end", async () => {
  const f = forge([100, 100]);
  const read = async (page: number) => {
    const p = await f.read(page);
    if (page === 2) return { ...p, next: true };
    return page === 3 ? { ...p, items: [200], next: false } : p;
  };
  expect(await readPages(read)).toEqual(upTo(201));
});

test("reading stops at the page that says the rest doesn't matter", async () => {
  const f = forge([100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100]);
  expect(await readPages(f.read, { more: (batch) => batch[0] < 200 })).toEqual(upTo(300));
  expect(Math.max(...f.asked)).toBeLessThan(8);
});

test("a cap on pages holds", async () => {
  const f = forge([100, 100, 100, 100]);
  expect(await readPages(f.read, { maxPages: 2 })).toEqual(upTo(200));
});

test("progress says how much has been read, and of how much if the forge counts", async () => {
  const seen = vi.fn();
  await readPages(forge([100, 100, 5]).read, { onProgress: seen });
  expect(seen.mock.calls[0]).toEqual([100, 205]);
  expect(seen.mock.lastCall).toEqual([205, 205]);
  seen.mockClear();
  await readPages(forge([100, 5], { last: false }).read, { onProgress: seen });
  expect(seen.mock.calls[0]).toEqual([100, null]);
});

test("a list that may stop early doesn't say of how many", async () => {
  const seen = vi.fn();
  await readPages(forge([100, 100, 5]).read, { onProgress: seen, more: () => true });
  expect(seen.mock.calls.map((c) => c[1])).toEqual([null, null, null]);
});

test("a page that fails fails the list, and the rest isn't asked for", async () => {
  const f = forge(upTo(40).map(() => 100));
  const read = async (page: number) => {
    const p = await f.read(page);
    if (page === 3) throw new Error("The forge returned 500");
    return p;
  };
  await expect(readPages(read)).rejects.toThrow("500");
  await wait(20);
  expect(f.asked.length).toBeLessThan(10);
});

// Forgejo and Gitea send a pull request's conversation whole, whatever page
// is asked for, with a count and no Link header; reviews come in pages, with
// a count alone.
test("a list with only a count is read until that many are there", async () => {
  const answer = (items: number[], total?: number) =>
    toPage<number>(
      new Response(JSON.stringify(items), { headers: total === undefined ? {} : { "X-Total-Count": String(total) } }),
      () => true,
    );
  const whole = vi.fn(async () => answer([1, 2, 3], 3));
  expect(await readPages(whole)).toEqual([1, 2, 3]);
  expect(whole).toHaveBeenCalledTimes(1);

  const parts = vi.fn(async (page: number) => answer(page === 1 ? [1, 2] : page === 2 ? [3, 4] : [5], 5));
  expect(await readPages(parts)).toEqual([1, 2, 3, 4, 5]);
  expect(parts).toHaveBeenCalledTimes(3);

  // The count can include entries the reader can't see.
  const fewer = vi.fn(async (page: number) => answer(page === 1 ? [1, 2] : [], 5));
  expect(await readPages(fewer)).toEqual([1, 2]);
});

test("the same page twice ends a list that says nothing about its end", async () => {
  const read = vi.fn(async () => toPage<number>(new Response("[1,2,3]"), () => true));
  expect(await readPages(read)).toEqual([1, 2, 3]);
  expect(read).toHaveBeenCalledTimes(2);
});
