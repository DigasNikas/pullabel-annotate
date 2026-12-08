// Pager moves through a long list a page at a time and says where you are.
export const PAGE = 25;

export function pageOf<T>(all: T[], page: number): T[] {
  return all.slice(page * PAGE, (page + 1) * PAGE);
}

export function Pager({ page, total, onPage }: { page: number; total: number; onPage: (p: number) => void }) {
  if (total <= PAGE) return null;
  const last = Math.ceil(total / PAGE) - 1;
  const from = page * PAGE + 1;
  const to = Math.min(total, (page + 1) * PAGE);
  return (
    <div className="pager">
      <button type="button" aria-label="Previous page" disabled={page === 0} onClick={() => onPage(page - 1)}>
        ‹
      </button>
      <span className="muted small">
        {from}–{to} of {total}
      </span>
      <button type="button" aria-label="Next page" disabled={page >= last} onClick={() => onPage(page + 1)}>
        ›
      </button>
    </div>
  );
}
