// limiter returns a function that runs tasks at most n at a time, in the
// order they were given. Pages that look up many MRs on the forge use it, so
// a long list doesn't fire hundreds of requests at once into its rate limit.
export function limiter(n: number) {
  let active = 0;
  const waiting: (() => void)[] = [];
  return async function run<T>(task: () => Promise<T>): Promise<T> {
    if (active >= n) await new Promise<void>((resolve) => waiting.push(resolve));
    active++;
    try {
      return await task();
    } finally {
      active--;
      waiting.shift()?.();
    }
  };
}

// forgeLookups is shared by the pages that read MR titles in bulk.
export const forgeLookups = limiter(4);
