// How every client reads a list that comes in pages.
import { limiter } from "../limit";

// A page of a list, and what its response says about the rest.
export type Page<T> = {
  items: T[];
  next: boolean | null; // whether another page follows; null if it doesn't say
  last: number | null; // the last page's number, where the forge says
  total: number | null; // entries in the whole list, where the forge counts
  full: boolean; // whether there may be more, going by the entries alone
};

// Told while a list is read: entries so far, and of how many if it's known
// that all of them will be read.
export type OnProgress = (read: number, total: number | null) => void;

// What a search can be given: a way to stop it and one to follow it.
export type SearchOptions = { signal?: AbortSignal; onProgress?: OnProgress };

const number = (header: string | null) => (header && /^\d+$/.test(header) ? Number(header) : null);

// toPage reads what the headers say. A short page doesn't end a list: GitLab
// cuts a page first and then leaves out what the person can't see, and a
// server can cap pages at a size of its own. So the Link header decides;
// `full` is for lists without one.
export async function toPage<T>(res: Response, full: (items: T[]) => boolean): Promise<Page<T>> {
  const items = (await res.json()) as T[];
  const link = res.headers.get("Link");
  const last = link?.match(/<[^>]*[?&]page=(\d+)[^>]*>;\s*rel="?last"?/);
  return {
    items,
    next: link === null ? null : /rel="?next"?/.test(link),
    last: last ? Number(last[1]) : null,
    total: number(res.headers.get("X-Total") ?? res.headers.get("X-Total-Count")),
    full: full(items),
  };
}

// Pages are read four at a time, across all lists. A list's first page
// doesn't wait: a long search mustn't hold up the rest of the app.
const AT_ONCE = 4;
const turns = limiter(AT_ONCE);

type Options<T> = {
  more?: (items: T[]) => boolean; // false at the first page after which the rest doesn't matter
  maxPages?: number;
  onProgress?: OnProgress;
};

// readPages reads a list to its end and returns its entries in order.
//
// Without a Link header it goes one page at a time, until it has as many as
// the forge counts, or a page isn't full. Forgejo and Gitea send some lists
// whole whatever page is asked for (a pull request's conversation), so a
// page that only repeats the one before ends the list too.
export async function readPages<T>(read: (page: number) => Promise<Page<T>>, o: Options<T> = {}): Promise<T[]> {
  const pages: T[][] = [];
  let end = o.maxPages ?? Infinity; // nothing past this page is wanted
  let entries = 0;
  let before = "";
  const one = async (page: number) => {
    const p = await read(page);
    let more = p.next;
    if (more === null) {
      const same = before !== "" && JSON.stringify(p.items) === before;
      before = JSON.stringify(p.items);
      if (same) p.items = [];
      more = !same && p.items.length > 0 && (p.total === null ? p.full : entries + p.items.length < p.total);
    }
    pages[page - 1] = p.items;
    entries += p.items.length;
    o.onProgress?.(entries, o.more ? null : p.total);
    if (!more || (o.more && !o.more(p.items))) end = Math.min(end, page);
    return p;
  };

  const first = await one(1);
  let known = first.last ?? Infinity;
  let page = 2;
  const reader = async () => {
    while (page <= Math.min(end, known)) {
      const mine = page++;
      const p = await turns(() => one(mine));
      // The list may have grown since the first page counted it.
      if (p.next && mine >= known) known = mine + 1;
    }
  };
  try {
    await Promise.all(Array.from({ length: first.next === null ? 1 : AT_ONCE }, reader));
  } catch (e) {
    end = 0; // the other readers stop after the page they're on
    throw e;
  }
  return pages.slice(0, end).flat();
}
